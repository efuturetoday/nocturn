import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  afterNextRender,
  afterRenderEffect,
  computed,
  inject,
  input,
  model,
  output,
  signal,
} from '@angular/core';
import { LucideChevronDown } from '@lucide/angular';
import { NLed } from './led';
import { tabSpot, type NPager } from './pager';
import type { Choice } from './types';

export type TabKey = 'ArrowLeft' | 'ArrowRight' | 'Home' | 'End';

/** The tab an arrow, Home or End key moves to from `value`, skipping locked ones; null when none. */
export function stepTab(items: readonly Choice[], value: string | null, key: TabKey): string | null {
  const open = items.filter((t) => !t.locked);
  if (open.length === 0) return null;
  if (key === 'Home') return open[0].value;
  if (key === 'End') return open[open.length - 1].value;
  const step = key === 'ArrowRight' ? 1 : -1;
  for (let i = items.findIndex((t) => t.value === value) + step; i >= 0 && i < items.length; i += step) {
    if (!items[i].locked) return items[i].value;
  }
  return null;
}

/** Where the underline sits at a tab position: between two tabs, its left edge and width run between theirs. */
export function indicatorAt(
  spot: number,
  boxes: readonly { left: number; width: number }[],
): { left: number; width: number } | null {
  if (boxes.length === 0 || spot < 0) return null;
  const last = boxes.length - 1;
  const s = Math.min(spot, last);
  const i = Math.floor(s);
  const f = s - i;
  const a = boxes[i];
  if (f === 0) return { left: a.left, width: a.width };
  const b = boxes[i + 1];
  return { left: a.left + (b.left - a.left) * f, width: a.width + (b.width - a.width) * f };
}

/** The tab row's scroll that keeps `box` in view with `pad` to spare, or null when it already is. */
export function keepInView(
  box: { left: number; width: number },
  scrollLeft: number,
  clientWidth: number,
  pad: number,
): number | null {
  if (box.left - pad < scrollLeft) return Math.max(0, box.left - pad);
  if (box.left + box.width + pad > scrollLeft + clientWidth) return box.left + box.width + pad - clientWidth;
  return null;
}

/**
 * Page tabs and the holder switcher: Mono 12 cap labels 22px apart, the active one in text with a 2px
 * underline sitting on the hairline. `sub` gives a second Mono 11 line (holder, agent, device).
 * A count is part of the label (`WAITING 2`), after an ask LED when `countAsk`. The row scrolls sideways when it
 * does not fit. No chips.
 *
 * A `menu` tab stands for a choice made elsewhere (the permission tree's other holders): a chevron
 * after its label, and pressing it while it is chosen emits `reselect`, which opens that choice.
 *
 * A tablist with roving focus: arrow keys, Home and End move to a tab and choose it. Given the page's
 * `n-pager` (`[pager]="pager"`), the underline follows the pager's scroll position while the content
 * is dragged, the label nearest to it lights, the row keeps the underline in view, and the tabs name
 * their panes (`aria-controls`).
 */
@Component({
  selector: 'n-tabs',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NLed, LucideChevronDown],
  template: `
    @for (t of items(); track t.value; let i = $index) {
      <button
        type="button"
        role="tab"
        [attr.id]="pager()?.tabId(t.value)"
        [attr.aria-controls]="pager()?.paneId(t.value)"
        [class.on]="lit() === i"
        [attr.aria-selected]="value() === t.value"
        [attr.aria-haspopup]="t.menu ? 'dialog' : null"
        [attr.tabindex]="focusable() === t.value ? 0 : -1"
        [disabled]="t.locked"
        (click)="choose(t.value)"
      >
        <span class="label" [class.ident]="t.ident"
          >{{ t.label }}
          @if (t.menu) {
            <svg lucideChevronDown class="menu" [size]="12" [strokeWidth]="2" aria-hidden="true" />
          }
          @if (t.count !== undefined && t.count !== '') {
            <span class="count" [class.ask]="t.countAsk"
              >@if (t.countAsk) {<n-led state="ask" />}{{ t.count }}</span
            >
          }
        </span>
        @if (t.sub) {
          <span class="sub">{{ t.sub }}</span>
        }
      </button>
    }
    <span class="bar" aria-hidden="true"></span>
  `,
  styleUrl: './tabs.scss',
  host: { role: 'tablist', '[attr.aria-label]': 'label()', '(keydown)': 'key($event)' },
})
export class NTabs {
  readonly items = input.required<readonly Choice[]>();
  readonly value = model<string | null>(null);
  readonly label = input<string>();
  /** The pager under the tabs, whose drag the underline follows. */
  readonly pager = input<NPager>();
  /** The chosen tab was pressed again: a `menu` tab opens what chooses its value. */
  readonly reselect = output<string>();

  private readonly el = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  /** Bumped when the row or a tab changes size (fonts, counts), so the underline is measured again. */
  private readonly sized = signal(0);

  /** Where the underline is, in tabs: the pager's position while there is one, else the value's tab. */
  protected readonly spot = computed(() => {
    const p = this.pager();
    if (p && p.panes().length) return tabSpot(p.position(), p.tabOf());
    return this.items().findIndex((t) => t.value === this.value());
  });
  protected readonly lit = computed(() => Math.round(this.spot()));
  /** The tab that takes focus from outside the row: the chosen one, else the first open one. */
  protected readonly focusable = computed(() => {
    const items = this.items();
    const v = this.value();
    return items.some((t) => t.value === v && !t.locked) ? v : (items.find((t) => !t.locked)?.value ?? null);
  });

  constructor() {
    const destroy = inject(DestroyRef);
    afterRenderEffect(() => {
      this.sized();
      this.items();
      this.place(this.spot());
    });
    afterNextRender(() => {
      if (typeof ResizeObserver !== 'function') return;
      const ro = new ResizeObserver(() => this.sized.update((n) => n + 1));
      // Watching the row's inner box catches every tab: a tab that grows widens the content.
      ro.observe(this.el);
      for (const b of this.buttons()) ro.observe(b);
      destroy.onDestroy(() => ro.disconnect());
    });
  }

  protected choose(v: string): void {
    if (v === this.value()) this.reselect.emit(v);
    else this.value.set(v);
  }

  protected key(ev: KeyboardEvent): void {
    if (ev.key !== 'ArrowLeft' && ev.key !== 'ArrowRight' && ev.key !== 'Home' && ev.key !== 'End') return;
    const next = stepTab(this.items(), this.value(), ev.key);
    if (next === null) return;
    ev.preventDefault();
    this.value.set(next);
    this.buttons()[this.items().findIndex((t) => t.value === next)]?.focus();
  }

  private buttons(): HTMLButtonElement[] {
    return [...this.el.querySelectorAll<HTMLButtonElement>(':scope > button')];
  }

  /** Puts the underline at `spot` and scrolls the row so that it stays in view. */
  private place(spot: number): void {
    const bar = this.el.querySelector<HTMLElement>(':scope > .bar');
    if (!bar) return;
    const at = indicatorAt(
      spot,
      this.buttons().map((b) => ({ left: b.offsetLeft, width: b.offsetWidth })),
    );
    if (!at) {
      bar.style.visibility = 'hidden';
      return;
    }
    bar.style.visibility = '';
    bar.style.width = `${at.width}px`;
    bar.style.transform = `translateX(${at.left}px)`;
    const to = keepInView(at, this.el.scrollLeft, this.el.clientWidth, 16);
    if (to !== null) this.el.scrollLeft = to;
  }
}
