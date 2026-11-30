import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  InjectionToken,
  afterNextRender,
  booleanAttribute,
  computed,
  effect,
  inject,
  input,
  signal,
  viewChild,
} from '@angular/core';
import type { WidgetSize } from '../../core/protocol/nocturn-protocol';
import { nextTask, readTheme } from '../tokens';
import { drawChart, type DrawnChart, type Probe } from './chart';
import { BlockProblem } from './problem';
import { placeReadout, readoutText } from './readout';
import type { BlockRenderer, SaveOption } from './renderer';
import { download, fileName } from './save';

/** What draws a chart: Vega, in the app (chart.ts); a spec hands one of its own. */
export const DRAW_CHART = new InjectionToken<typeof drawChart>('DRAW_CHART', {
  providedIn: 'root',
  factory: () => drawChart,
});

/** A chart's height in a tall cell of a panel, against the inline 200. */
const TALL_HEIGHT = 340;
/** How long the readout stays after a finger that scrubbed lifts. */
const LINGER_MS = 1200;
/** How far a finger moves before it scrubs, or before it is a scroll the page takes. */
const SLOP = 8;
/** Where a pointer hovers: a mouse or a pen over a screen that has one (a-spec, "Hover and pressed"). */
const FINE_HOVER = '(hover: hover) and (pointer: fine)';

/**
 * A chart block's renderer: Vega draws the spec into the plot as SVG (chart.ts), again when the
 * width changes, in the colours on the page when it draws (the block shell draws it anew when they
 * change). Saves as PNG and SVG.
 *
 * The chart is read where it is pointed at (ADR-33, readout.ts): a hairline rule at the data's x
 * nearest to the pointer with a small square on every series there, and beside it a readout of the
 * x and each series' value (a box on `surface` in a `rule-strong` outline, labels in capitals,
 * values in Mono), kept inside the chart, on the rule's left near the right edge. A chart where an x
 * means nothing (a pie, a heatmap) reads the nearest mark's own fields the same way.
 *
 * - A mouse or a pen (a fine pointer that hovers) reads by hovering; leaving the chart takes it away.
 *   A click does nothing more.
 * - A finger scrubs: drawn sideways along the chart it reads under the finger, and the readout stays
 *   a moment after it lifts. A tap reads at its x until a tap elsewhere. A finger moved up or down
 *   scrolls the page, as it would anywhere (`touch-action: pan-y`).
 * - A key: with the chart focused, Left and Right step the rule over the data's x values (Up and Down
 *   too where bars lie along y), Home and End go to the ends, Escape takes it away; what it reads is
 *   said to a screen reader.
 *
 * Full screen, a chart with a continuous axis pans with one finger (or the mouse) and zooms with two
 * (or the wheel) (chart.ts), and it is read the same way meanwhile.
 */
@Component({
  selector: 'app-chart-view',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [BlockProblem],
  template: `
    @if (error(); as e) {
      <app-block-problem [text]="'Could not draw this chart: ' + e" />
    } @else if (!ready()) {
      <div class="loading" role="progressbar" aria-label="Drawing the chart"><i></i><i></i></div>
    }
    <div
      #plot
      class="plot"
      [class.zoomable]="full()"
      [class.readable]="readable()"
      [attr.role]="readable() ? 'group' : 'img'"
      [attr.aria-roledescription]="readable() ? 'chart' : null"
      [attr.aria-label]="ariaLabel()"
      [attr.tabindex]="readable() ? 0 : null"
      (pointerdown)="down($event)"
      (pointermove)="move($event)"
      (pointerup)="up($event)"
      (pointercancel)="cancel($event)"
      (pointerleave)="leave($event)"
      (wheel)="full() && again()"
      (keydown)="key($event)"
      (blur)="blurred()"
    ></div>
    @if (probe(); as p) {
      <div class="cursor" [class.on]="shown()" [class.compact]="!!compact()" aria-hidden="true">
        @if (p.rule; as r) {
          @if (r.axis === 'x') {
            <i class="rule" [style.left.px]="r.at" [style.top.px]="p.area.top" [style.height.px]="p.area.height"></i>
          } @else {
            <i
              class="rule across"
              [style.top.px]="r.at"
              [style.left.px]="p.area.left"
              [style.width.px]="p.area.width"
            ></i>
          }
        }
        @for (m of p.marks; track $index) {
          <i class="dot" [style.left.px]="m.x" [style.top.px]="m.y" [style.border-color]="m.colour"></i>
        }
        <div
          #box
          class="readout"
          [style.left.px]="place().left"
          [style.top.px]="place().top"
          [style.visibility]="measured() ? null : 'hidden'"
        >
          @if (p.readout.title) {
            <span class="heading">{{ p.readout.title }}</span>
          }
          @for (row of p.readout.rows; track $index) {
            <span class="row">
              @if (row.colour) {
                <i class="swatch" [style.background-color]="row.colour"></i>
              }
              @if (row.key) {
                <span class="key">{{ row.key }}</span>
              }
              <span class="value">{{ row.value }}</span>
            </span>
          }
          @if (p.readout.more) {
            <span class="more">{{ p.readout.more }} more</span>
          }
        </div>
      </div>
    }
    <span class="said" aria-live="polite">{{ said() }}</span>
  `,
  host: { '(document:pointerdown)': 'outside($event)' },
  styleUrl: './chart-view.scss',
})
export class ChartView implements BlockRenderer {
  readonly body = input.required<string>();
  readonly label = input('');
  readonly full = input(false, { transform: booleanAttribute });
  /** In a cell of a panel: drawn at the inline height, and taller in a tall cell. */
  readonly compact = input<WidgetSize | null>(null);

  protected readonly ready = signal(false);
  protected readonly error = signal('');
  /** The chart can be read: some mark carries a value. */
  protected readonly readable = signal(false);
  /** What the chart reads where it was last pointed at; kept while it fades out. */
  protected readonly probe = signal<Probe | null>(null);
  protected readonly shown = signal(false);
  /** What a screen reader is told: the readout a key stepped to. */
  protected readonly said = signal('');
  protected readonly ariaLabel = computed(() => {
    const name = this.label() || 'Chart';
    return this.readable() ? `${name}. Arrow keys read its values.` : name;
  });

  private readonly plot = viewChild.required<ElementRef<HTMLElement>>('plot');
  private readonly box = viewChild<ElementRef<HTMLElement>>('box');
  private readonly boxSize = signal({ width: 0, height: 0 });
  protected readonly measured = computed(() => this.boxSize().width > 0);
  private readonly bounds = signal({ width: 0, height: 0 });
  /** Where the readout's box stands: beside the rule, inside the chart. */
  protected readonly place = computed(() => {
    const p = this.probe();
    return p ? placeReadout(p, this.boxSize(), this.bounds()) : { left: 0, top: 0, flipped: false };
  });

  private readonly hostEl = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly fine = typeof matchMedia === 'function' ? matchMedia(FINE_HOVER) : null;
  private readonly width = signal(0);
  private readonly drawChart = inject(DRAW_CHART);
  private readonly destroyRef = inject(DestroyRef);
  private drawn: DrawnChart | null = null;
  private generation = 0;
  private gone = false;
  /** What the readout follows: a hovering pointer, a scrubbing finger, a tap, a key. */
  private by: 'hover' | 'touch' | 'tap' | 'key' | null = null;
  /** The finger on the chart, and whether it scrubs yet. */
  private finger: { id: number; x: number; y: number; scrubbing: boolean } | null = null;
  /** Where the pointer was last, to read again after a zoom. */
  private last: { x: number; y: number } | null = null;
  private frame = 0;
  private linger: ReturnType<typeof setTimeout> | null = null;

  constructor() {
    const host = this.hostEl;
    afterNextRender(() => {
      if (typeof ResizeObserver === 'undefined') return;
      const ro = new ResizeObserver(([entry]) => {
        const w = Math.floor(entry.contentRect.width);
        if (Math.abs(w - this.width()) >= 8) this.width.set(w);
        this.bounds.set({ width: entry.contentRect.width, height: entry.contentRect.height });
      });
      const r = host.getBoundingClientRect();
      this.width.set(Math.floor(r.width));
      this.bounds.set({ width: r.width, height: r.height });
      ro.observe(host);
      this.destroyRef.onDestroy(() => ro.disconnect());
    });
    // The readout's box is measured as it changes, and placed by its size.
    effect((onCleanup) => {
      const box = this.box()?.nativeElement;
      if (!box || typeof ResizeObserver === 'undefined') return;
      const ro = new ResizeObserver(() => {
        this.boxSize.set({ width: box.offsetWidth, height: box.offsetHeight });
        this.bounds.set({ width: host.clientWidth, height: host.clientHeight });
      });
      ro.observe(box);
      onCleanup(() => ro.disconnect());
    });
    effect(() => {
      const body = this.body();
      const width = this.width();
      const height = this.full()
        ? Math.max(240, Math.round(window.innerHeight / 2))
        : this.compact() === 'tall'
          ? TALL_HEIGHT
          : undefined;
      if (width > 0) void this.draw(body, width, height, this.full(), !!this.compact());
    });
    this.destroyRef.onDestroy(() => {
      this.gone = true;
      cancelAnimationFrame(this.frame);
      this.stopLinger();
      this.drawn?.destroy();
    });
  }

  saveOptions(): SaveOption[] {
    return [
      { text: 'Download PNG', handler: () => void this.save('png') },
      { text: 'Download SVG', handler: () => void this.save('svg') },
    ];
  }

  private async save(format: 'png' | 'svg'): Promise<void> {
    const data = await (format === 'png' ? this.drawn?.png() : this.drawn?.svg());
    if (data)
      await download(fileName(this.label(), 'chart', format), format === 'png' ? 'image/png' : 'image/svg+xml', data);
  }

  /** A finger comes down: it may scrub, tap, or scroll the page. A second finger pinches. */
  protected down(e: PointerEvent): void {
    if (e.pointerType !== 'touch') return;
    this.finger = e.isPrimary ? { id: e.pointerId, x: e.clientX, y: e.clientY, scrubbing: false } : null;
    if (this.finger) this.stopLinger();
  }

  /** A hovering pointer reads where it is; a finger drawn sideways scrubs. */
  protected move(e: PointerEvent): void {
    if (e.pointerType !== 'touch') {
      if (this.fine?.matches) this.follow(e.clientX, e.clientY, 'hover');
      return;
    }
    const f = this.finger;
    if (!f || f.id !== e.pointerId) return;
    if (!f.scrubbing) {
      const dx = Math.abs(e.clientX - f.x);
      const dy = Math.abs(e.clientY - f.y);
      if (Math.max(dx, dy) < SLOP) return;
      // Up or down is a scroll of the page, which takes it (inline); full screen, every drag pans.
      if (dy > dx && !this.full()) {
        this.finger = null;
        return;
      }
      f.scrubbing = true;
    }
    this.follow(e.clientX, e.clientY, 'touch');
  }

  /** A finger lifts: after a scrub the readout stays a moment; a tap reads at its x. */
  protected up(e: PointerEvent): void {
    const f = this.finger;
    if (e.pointerType !== 'touch' || !f || f.id !== e.pointerId) return;
    this.finger = null;
    if (f.scrubbing) {
      this.lingerThenHide();
      return;
    }
    this.last = { x: e.clientX, y: e.clientY };
    this.by = 'tap';
    this.show(this.drawn?.probe(e.clientX, e.clientY) ?? null);
  }

  protected cancel(e: PointerEvent): void {
    if (e.pointerType !== 'touch') return;
    if (this.finger?.scrubbing) this.hide();
    this.finger = null;
  }

  /** A hovering pointer that leaves the chart takes the readout with it. */
  protected leave(e: PointerEvent): void {
    if (e.pointerType !== 'touch' && this.by === 'hover') this.hide();
  }

  /** A zoom moved the data under a pointer that stayed: read there again. */
  protected again(): void {
    if (this.last && (this.by === 'hover' || this.by === 'touch' || this.by === 'tap'))
      this.follow(this.last.x, this.last.y, this.by);
  }

  /** The keys of a focused chart: step the rule, go to an end, take it away. */
  protected key(e: KeyboardEvent): void {
    const d = this.drawn;
    if (!d?.reads) return;
    if (e.key === 'Escape') {
      if (!this.shown()) return; // full screen, Escape closes it
      e.preventDefault();
      e.stopPropagation();
      this.hide();
      this.said.set('');
      return;
    }
    const along = d.reads === 'y';
    const steps: Record<string, -1 | 1 | 'first' | 'last' | undefined> = {
      ArrowRight: 1,
      ArrowLeft: -1,
      ArrowDown: along ? 1 : undefined,
      ArrowUp: along ? -1 : undefined,
      Home: 'first',
      End: 'last',
    };
    const by = steps[e.key];
    if (by === undefined) return;
    e.preventDefault();
    const p = d.step(this.shown() ? this.probe() : null, by);
    this.by = 'key';
    this.show(p);
    if (p) this.said.set(readoutText(p.readout));
  }

  protected blurred(): void {
    if (this.by === 'key') this.hide();
  }

  /** A press anywhere outside the chart takes the readout away. */
  protected outside(e: PointerEvent): void {
    if (this.shown() && !this.hostEl.contains(e.target as Node)) this.hide();
  }

  /** Read at (x, y) on the next frame: a pointer moves more often than the screen draws. */
  private follow(x: number, y: number, by: 'hover' | 'touch' | 'tap'): void {
    this.last = { x, y };
    this.by = by;
    this.stopLinger();
    if (this.frame) return;
    this.frame = requestAnimationFrame(() => {
      this.frame = 0;
      if (!this.last || !this.by || this.by === 'key') return;
      this.show(this.drawn?.probe(this.last.x, this.last.y) ?? null);
    });
  }

  private show(p: Probe | null): void {
    if (!p) {
      this.hide();
      return;
    }
    this.probe.set(p);
    this.shown.set(true);
  }

  private hide(): void {
    this.stopLinger();
    this.by = null;
    this.shown.set(false);
  }

  private lingerThenHide(): void {
    this.stopLinger();
    this.linger = setTimeout(() => this.hide(), LINGER_MS);
  }

  private stopLinger(): void {
    if (this.linger) clearTimeout(this.linger);
    this.linger = null;
  }

  private async draw(body: string, width: number, height?: number, zoom = false, compact = false): Promise<void> {
    const gen = ++this.generation;
    this.hide();
    this.probe.set(null);
    const el = this.plot().nativeElement;
    await nextTask();
    if (gen !== this.generation) return;
    try {
      // One view per plot: the old one goes before the new one draws into the same element.
      this.drawn?.destroy();
      this.drawn = null;
      el.replaceChildren();
      const next = await this.drawChart(el, body, readTheme(), width, height, { zoom, compact });
      if (gen !== this.generation || this.gone) {
        next.destroy();
        return;
      }
      this.drawn = next;
      this.readable.set(!!next.reads);
      this.error.set('');
      this.ready.set(true);
    } catch (e) {
      if (gen !== this.generation || this.gone) return;
      this.readable.set(false);
      this.error.set(e instanceof Error ? e.message : String(e));
    }
  }
}
