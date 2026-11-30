import { NgTemplateOutlet } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  Directive,
  ElementRef,
  TemplateRef,
  afterNextRender,
  afterRenderEffect,
  computed,
  contentChildren,
  inject,
  input,
  model,
  signal,
  untracked,
} from '@angular/core';
import { IonContent } from '@ionic/angular/standalone';
import type { Choice } from './types';

/** A drag that starts this close to the pager's left edge belongs to the drawer and to swipe-back. */
export const PAGER_EDGE = 24;
/**
 * Ionic's gestures decide after 10px of travel and test where the finger is then, so the drawer's
 * `maxEdgeStart` is the pager's edge plus that travel: every drag the pager leaves alone opens it.
 */
export const MENU_EDGE = PAGER_EDGE + 10;
/** Without `scrollend` (WebKit before 26), the scroll counts as settled after this long without a scroll event. */
export const SETTLE_MS = 120;
/** How close to a page boundary the scroll must rest to count as settled on that page. */
const SNAP_TOLERANCE = 0.01;

/** Where the pager is, in panes: 1.5 is halfway from the second to the third. Null while it has no width. */
export function pagePosition(scrollLeft: number, width: number): number | null {
  return width > 0 ? scrollLeft / width : null;
}

/** The pane the scroll rests on, or null while it is between two (still dragging or snapping). */
export function settledIndex(position: number, count: number): number | null {
  if (count === 0) return null;
  const i = Math.round(position);
  if (Math.abs(position - i) > SNAP_TOLERANCE) return null;
  return Math.min(Math.max(i, 0), count - 1);
}

/** The panes to have rendered: those the scroll shows now and the neighbours of the one it rests on. */
export function nearPanes(position: number, resting: number, count: number): number[] {
  const near = new Set([Math.floor(position), Math.ceil(position), resting - 1, resting, resting + 1]);
  return [...near].filter((i) => i >= 0 && i < count).sort((a, b) => a - b);
}

/**
 * A pager position as a position along the tab row: panes are the unlocked tabs, so pane `i` is tab
 * `tabOf[i]`, and between two panes the tab position runs linearly between theirs.
 */
export function tabSpot(position: number, tabOf: readonly number[]): number {
  if (tabOf.length === 0) return 0;
  const last = tabOf.length - 1;
  const p = Math.min(Math.max(position, 0), last);
  const i = Math.min(Math.floor(p), last);
  const f = p - i;
  return f === 0 ? tabOf[i] : tabOf[i] + (tabOf[i + 1] - tabOf[i]) * f;
}

/** A template for the panes: `<ng-template nPane let-v>` serves every tab, `nPane="value"` one tab. */
@Directive({ selector: 'ng-template[nPane]' })
export class NPane {
  readonly for = input<string>('', { alias: 'nPane' });
  readonly template = inject<TemplateRef<NPaneContext>>(TemplateRef);

  static ngTemplateContextGuard(_dir: NPane, ctx: unknown): ctx is NPaneContext {
    return true;
  }
}

export interface NPaneContext {
  /** The value of the tab this pane belongs to. */
  $implicit: string;
}

let pagers = 0;

/**
 * The page under a tab row, one pane per tab, side by side in a horizontal scroll container that
 * snaps (`scroll-snap-type: x mandatory`): the content follows the finger, both panes show while
 * dragging, and the release snaps with the platform's own momentum. Each pane is an `ion-content` of
 * its own, so each tab keeps its scroll position and can hold an `ion-refresher`.
 *
 * - Bound to the tabs: `<n-tabs [pager]="pager">` reads `position` and moves its indicator with the
 *   drag; both bind the same `value`, and a new value from a tap scrolls the pager there (at once
 *   under reduced motion).
 * - A pane is rendered once it is in view or next to the one shown, and kept from then on.
 * - Panes other than the shown one are `inert`: out of the tab order and the accessibility tree.
 * - A drag that starts within `PAGER_EDGE` of the left edge does not move it (a strip with
 *   `touch-action: pan-y`), so the drawer and swipe-back keep the edge; a tap there passes through.
 * - Locked tabs have no pane.
 */
@Component({
  selector: 'n-pager',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [IonContent, NgTemplateOutlet],
  template: `
    @for (p of panes(); track p.value; let i = $index) {
      <ion-content
        class="pane"
        [attr.role]="panes().length > 1 ? 'tabpanel' : null"
        [id]="paneId(p.value)"
        [attr.aria-labelledby]="tabId(p.value)"
        [attr.inert]="i === resting() ? null : ''"
      >
        <div class="edge" aria-hidden="true" (click)="passTap($event)"></div>
        @if (shown().has(p.value)) {
          <ng-container *ngTemplateOutlet="templateFor(p.value); context: { $implicit: p.value }" />
        }
      </ion-content>
    }
  `,
  styleUrl: './pager.scss',
})
export class NPager {
  readonly items = input.required<readonly Choice[]>();
  readonly value = model<string | null>(null);

  private readonly el = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly templates = contentChildren(NPane);
  private readonly base = `n-pager-${++pagers}`;

  /** The tabs that have a pane. */
  readonly panes = computed(() => this.items().filter((t) => !t.locked));
  /** For each pane, the index of its tab in `items`. */
  readonly tabOf = computed(() => this.items().flatMap((t, i) => (t.locked ? [] : [i])));
  /** Where the scroll is, in panes (fractional while dragging). */
  readonly position = signal(0);
  /** The pane the scroll last came to rest on. */
  readonly resting = signal(0);
  /** The panes rendered so far, by value. */
  protected readonly shown = signal<ReadonlySet<string>>(new Set());

  private touching = false;
  private aligned = false;
  private shownValue: string | null = null;
  private settleTimer: ReturnType<typeof setTimeout> | undefined;

  constructor() {
    const destroy = inject(DestroyRef);

    // A value from outside (a tab tapped, the page's own choice): go to its pane.
    afterRenderEffect(() => {
      const panes = this.panes();
      const value = this.value();
      untracked(() => this.follow(panes, value));
    });

    afterNextRender(() => {
      const el = this.el;
      const onScroll = () => this.onScroll();
      const onScrollEnd = () => this.settle();
      const onTouchStart = () => {
        this.touching = true;
      };
      const onTouchEnd = (e: TouchEvent) => {
        this.touching = e.touches.length > 0;
        this.settleSoon();
      };
      el.addEventListener('scroll', onScroll, { passive: true });
      el.addEventListener('scrollend', onScrollEnd);
      el.addEventListener('touchstart', onTouchStart, { passive: true });
      el.addEventListener('touchend', onTouchEnd, { passive: true });
      el.addEventListener('touchcancel', onTouchEnd, { passive: true });
      const sized = typeof ResizeObserver === 'function' ? new ResizeObserver(() => this.resized()) : null;
      sized?.observe(el);
      this.resized();
      destroy.onDestroy(() => {
        el.removeEventListener('scroll', onScroll);
        el.removeEventListener('scrollend', onScrollEnd);
        el.removeEventListener('touchstart', onTouchStart);
        el.removeEventListener('touchend', onTouchEnd);
        el.removeEventListener('touchcancel', onTouchEnd);
        sized?.disconnect();
        clearTimeout(this.settleTimer);
      });
    });
  }

  /** The id of the pane of `value`, for the tab's `aria-controls`. */
  paneId(value: string): string | null {
    const i = this.panes().findIndex((p) => p.value === value);
    return i < 0 ? null : `${this.base}-pane-${i}`;
  }

  /** The id the tab of `value` carries, which names its pane. */
  tabId(value: string): string | null {
    const i = this.panes().findIndex((p) => p.value === value);
    return i < 0 ? null : `${this.base}-tab-${i}`;
  }

  protected templateFor(value: string): TemplateRef<NPaneContext> | null {
    const all = this.templates();
    return (all.find((t) => t.for() === value) ?? all.find((t) => !t.for()))?.template ?? null;
  }

  /** A tap on the edge strip goes to what lies under it. */
  protected passTap(ev: MouseEvent): void {
    const strip = ev.currentTarget as HTMLElement;
    strip.style.pointerEvents = 'none';
    const under = document.elementFromPoint?.(ev.clientX, ev.clientY);
    strip.style.pointerEvents = '';
    if (!under || under === strip) return;
    const field = under.closest('input, textarea, select, [contenteditable]');
    if (field instanceof HTMLElement) {
      field.focus();
      return;
    }
    under.dispatchEvent(
      new MouseEvent('click', {
        bubbles: true,
        cancelable: true,
        composed: true,
        clientX: ev.clientX,
        clientY: ev.clientY,
      }),
    );
  }

  private width(): number {
    return this.el.clientWidth;
  }

  private follow(panes: readonly Choice[], value: string | null): void {
    if (panes.length === 0) return;
    // A value with no pane (none chosen yet, a locked tab) shows the first.
    const found = panes.findIndex((p) => p.value === value);
    const target = found < 0 ? 0 : found;
    this.reveal(nearPanes(target, target, panes.length).map((i) => panes[i].value));
    const width = this.width();
    if (width === 0) return;
    // The same value at a new index (tabs came or went) is not a move the owner asked for.
    const jump = !this.aligned || value === this.shownValue || reducedMotion();
    this.shownValue = value;
    const at = pagePosition(this.el.scrollLeft, width) ?? 0;
    if (settledIndex(at, panes.length) === target) {
      this.rest(target);
      this.aligned = true;
      return;
    }
    if (jump) {
      this.el.scrollTo({ left: target * width, behavior: 'instant' });
      this.position.set(target);
      this.rest(target);
    } else {
      this.el.scrollTo({ left: target * width, behavior: 'smooth' });
    }
    this.aligned = true;
  }

  private onScroll(): void {
    const at = pagePosition(this.el.scrollLeft, this.width());
    if (at === null) return;
    this.position.set(at);
    const panes = this.panes();
    this.reveal(nearPanes(at, this.resting(), panes.length).map((i) => panes[i].value));
    this.settleSoon();
  }

  /** `scrollend` settles at once where there is one; this catches the rest (WebKit before 26). */
  private settleSoon(): void {
    clearTimeout(this.settleTimer);
    this.settleTimer = setTimeout(() => this.settle(), SETTLE_MS);
  }

  /** The scroll has stopped: the pane it rests on is the value. */
  private settle(): void {
    if (this.touching) return;
    const at = pagePosition(this.el.scrollLeft, this.width());
    if (at === null) return;
    this.position.set(at);
    const panes = this.panes();
    const i = settledIndex(at, panes.length);
    if (i === null) return;
    this.rest(i);
    const v = panes[i].value;
    this.shownValue = v;
    if (v !== this.value()) this.value.set(v);
  }

  private rest(i: number): void {
    this.resting.set(i);
    const panes = this.panes();
    this.reveal(nearPanes(i, i, panes.length).map((n) => panes[n].value));
  }

  private resized(): void {
    const width = this.width();
    this.el.style.setProperty('--n-pager-height', `${this.el.clientHeight}px`);
    if (width === 0) return;
    if (!this.aligned) {
      this.follow(this.panes(), this.value());
      return;
    }
    const i = this.resting();
    if (Math.abs(this.el.scrollLeft - i * width) > 1) this.el.scrollTo({ left: i * width, behavior: 'instant' });
    this.position.set(i);
  }

  private reveal(values: readonly string[]): void {
    const have = this.shown();
    if (values.every((v) => have.has(v))) return;
    this.shown.set(new Set([...have, ...values]));
  }
}

function reducedMotion(): boolean {
  return typeof window.matchMedia === 'function' && window.matchMedia('(prefers-reduced-motion: reduce)').matches;
}
