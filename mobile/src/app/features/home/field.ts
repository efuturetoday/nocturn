import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  NgZone,
  effect,
  inject,
  input,
  viewChild,
  type AfterViewInit,
  type OnDestroy,
} from '@angular/core';

/** Frames a second while the sweep moves: enough for a line that crosses the screen in seconds. */
const FPS = 12;
/** devicePixelRatio is capped: a third device pixel per CSS pixel buys nothing on faint dots. */
const MAX_DPR = 2;
/** Dot pitch in CSS px. */
const PITCH = 14;
/** A dot at rest, as alpha over the strong rule colour: there, and well under anything on it. */
const REST = 1;
/** A dot's side, CSS px. */
const DOT = 1.5;
/** How far behind the sweep a dot still glows, in CSS px. */
const TRAIL = 90;

/** Sweeps each time the field comes into view or the server comes back; then the matrix rests. */
export const SWEEPS = 1;

/** Whether the sweep still moves `elapsed` ms after it started. Motion that starts by itself and runs
    beside content has to stop within 5 s (WCAG 2.2.2) unless it can be paused, so a showing is a few
    seconds of sweep and then a still graticule. */
export function sweeping(elapsed: number, period: number, sweeps = SWEEPS): boolean {
  return elapsed >= 0 && elapsed < period * sweeps;
}

/** How bright a dot is, 0 to 1, given how far the sweep has passed it (negative: not yet reached). */
export function glow(behind: number): number {
  if (behind < 0 || behind > TRAIL) return 0;
  return 1 - behind / TRAIL;
}

/**
 * The start page's background: a sparse dot matrix, an instrument's graticule, and a sweep that
 * crosses it top to bottom in `period`, `sweeps` times each time the page comes into view or the
 * server comes back (one look at the server), and then rests: a still graticule, so nothing moves
 * beside the text for longer than a few seconds (WCAG 2.2.2). Dots behind the sweep glow and fade.
 * Offline (`live` false) the matrix stays, dimmer.
 *
 * What it costs is the point of its design:
 *
 * - one 2D canvas sized to the viewport (not the scroll height), devicePixelRatio capped at 2;
 * - drawn by a timer at 12 fps, not every animation frame, and only the band the sweep touched;
 * - stopped while the page is not on screen (`active`), while the app is hidden, and under
 *   prefers-reduced-motion, which draws one still frame;
 * - no allocation per frame: dot positions are laid out once per size;
 * - its ink is the faint text colour, read once from the theme and again when the theme changes,
 *   at low alpha, so what stands on it keeps its contrast.
 */
@Component({
  selector: 'app-home-field',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: '<canvas #canvas aria-hidden="true"></canvas>',
  styleUrl: './field.scss',
})
export class HomeField implements AfterViewInit, OnDestroy {
  /** The page is on screen. */
  readonly active = input(true);
  /** The server answers: the sweep runs. */
  readonly live = input(true);
  /** One sweep, ms. */
  readonly period = input(4000);
  /** Sweeps per showing. */
  readonly sweeps = input(SWEEPS);

  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly zone = inject(NgZone);
  private readonly canvas = viewChild.required<ElementRef<HTMLCanvasElement>>('canvas');

  private ctx: CanvasRenderingContext2D | null = null;
  private width = 0;
  private height = 0;
  private dpr = 1;
  private cols = 0;
  private rows = 0;
  /** Dot positions and size, snapped to device pixels so a dot is a crisp square, not a smear. */
  private xs = new Float32Array(0);
  private ys = new Float32Array(0);
  private size = 1;
  /** The matrix at rest: the strong rule colour. The glow: the faint text colour. */
  private ink = '';
  private lit = '';
  private timer: ReturnType<typeof setTimeout> | null = null;
  /** When this showing's sweep began; -1 until the field is next shown. */
  private start = -1;
  private lastY = -1;
  private readonly cleanup: (() => void)[] = [];
  private readonly reduced = matchMedia('(prefers-reduced-motion: reduce)');

  constructor() {
    effect(() => {
      this.active();
      this.live();
      this.period();
      this.sweeps();
      this.schedule();
    });
  }

  ngAfterViewInit(): void {
    this.ctx = this.canvas().nativeElement.getContext('2d');
    const resize = new ResizeObserver(() => this.resize());
    resize.observe(this.host.nativeElement);
    this.cleanup.push(() => resize.disconnect());

    const repaint = (): void => {
      this.readInk();
      this.full();
    };
    const theme = new MutationObserver(repaint);
    theme.observe(document.documentElement, { attributes: true, attributeFilter: ['class'] });
    const scheme = matchMedia('(prefers-color-scheme: dark)');
    scheme.addEventListener('change', repaint);
    const visible = (): void => this.schedule();
    document.addEventListener('visibilitychange', visible);
    this.reduced.addEventListener('change', visible);
    this.cleanup.push(
      () => theme.disconnect(),
      () => scheme.removeEventListener('change', repaint),
      () => document.removeEventListener('visibilitychange', visible),
      () => this.reduced.removeEventListener('change', visible),
    );
    this.readInk();
    this.resize();
    this.schedule();
  }

  ngOnDestroy(): void {
    this.stop();
    for (const fn of this.cleanup) fn();
  }

  /** The page, the app and the preference allow motion. */
  private shown(): boolean {
    return this.active() && this.live() && document.visibilityState === 'visible' && !this.reduced.matches;
  }

  private running(): boolean {
    return this.timer !== null;
  }

  /** Start or stop the timer to match the page, the app and the preference; a still frame when
      stopped. A showing sweeps once (`sweeps`); the next showing sweeps again. */
  private schedule(): void {
    if (!this.ctx) return;
    if (this.shown()) {
      if (this.start < 0) {
        this.start = performance.now();
        this.zone.runOutsideAngular(() => this.tick());
      }
    } else {
      this.start = -1;
      this.rest_();
    }
  }

  /** Stop and draw the matrix still. */
  private rest_(): void {
    this.stop();
    this.lastY = -1;
    this.full();
  }

  private stop(): void {
    if (this.timer !== null) clearTimeout(this.timer);
    this.timer = null;
  }

  private tick = (): void => {
    if (!sweeping(performance.now() - this.start, this.period(), this.sweeps())) {
      this.rest_();
      return;
    }
    this.frame();
    this.timer = setTimeout(this.tick, 1000 / FPS);
  };

  private readInk(): void {
    // Two theme roles as the browser resolved them for the theme that is on (a custom property's
    // computed value has its var() chain substituted).
    const style = getComputedStyle(this.host.nativeElement);
    this.ink = style.getPropertyValue('--n-rule').trim();
    this.lit = style.getPropertyValue('--n-text-faint').trim();
  }

  private resize(): void {
    // Read here too: a page is made before Ionic attaches it, and a detached element has no styles.
    this.readInk();
    const el = this.host.nativeElement;
    const canvas = this.canvas().nativeElement;
    this.width = el.clientWidth;
    this.height = el.clientHeight;
    this.dpr = Math.min(MAX_DPR, devicePixelRatio || 1);
    canvas.width = Math.round(this.width * this.dpr);
    canvas.height = Math.round(this.height * this.dpr);
    this.cols = Math.ceil(this.width / PITCH);
    this.rows = Math.ceil(this.height / PITCH);
    const snap = (v: number): number => Math.round(v * this.dpr) / this.dpr;
    this.size = Math.max(1, Math.round(DOT * this.dpr)) / this.dpr;
    this.xs = new Float32Array(this.cols);
    this.ys = new Float32Array(this.rows);
    for (let c = 0; c < this.cols; c++) this.xs[c] = snap(c * PITCH + PITCH / 2 - DOT / 2);
    for (let r = 0; r < this.rows; r++) this.ys[r] = snap(r * PITCH + PITCH / 2 - DOT / 2);
    this.full();
  }

  /** The whole matrix at rest, plus the sweep where it is. */
  private full(): void {
    const ctx = this.ctx;
    if (!ctx || !this.width) return;
    ctx.setTransform(this.dpr, 0, 0, this.dpr, 0, 0);
    ctx.clearRect(0, 0, this.width, this.height);
    ctx.fillStyle = this.ink;
    ctx.globalAlpha = this.live() ? REST : REST / 2;
    for (let r = 0; r < this.rows; r++) for (let c = 0; c < this.cols; c++) this.dot(c, r);
    ctx.globalAlpha = 1;
    if (this.running()) this.frame();
  }

  /** One frame: redraw only the rows between the trail's end and the sweep. */
  private frame(): void {
    const ctx = this.ctx;
    if (!ctx || !this.height) return;
    const t = ((performance.now() - this.start) % this.period()) / this.period();
    const y = t * (this.height + TRAIL);
    const from = Math.max(0, Math.floor((Math.min(y, this.lastY < 0 ? y : this.lastY) - TRAIL) / PITCH) - 1);
    const to = Math.min(this.rows - 1, Math.ceil(y / PITCH) + 1);
    // A new sweep starts at the top: the rows the last one left lit at the bottom go back to rest.
    const wrapped = this.lastY > y;
    this.lastY = y;
    ctx.setTransform(this.dpr, 0, 0, this.dpr, 0, 0);
    ctx.fillStyle = this.ink;
    if (wrapped) this.rest(Math.max(0, this.rows - Math.ceil(TRAIL / PITCH) - 2), this.rows - 1);
    ctx.clearRect(0, from * PITCH, this.width, (to - from + 1) * PITCH);
    ctx.globalAlpha = REST;
    for (let r = from; r <= to; r++) for (let c = 0; c < this.cols; c++) this.dot(c, r);
    ctx.fillStyle = this.lit;
    for (let r = from; r <= to; r++) {
      const g = glow(y - (r * PITCH + PITCH / 2));
      if (!g) continue;
      ctx.globalAlpha = g;
      for (let c = 0; c < this.cols; c++) this.dot(c, r);
    }
    // The sweep itself: one hairline.
    ctx.globalAlpha = 0.35;
    ctx.fillRect(0, Math.round(y * this.dpr) / this.dpr, this.width, 1 / this.dpr);
    ctx.globalAlpha = 1;
  }

  private rest(from: number, to: number): void {
    const ctx = this.ctx!;
    ctx.clearRect(0, from * PITCH, this.width, (to - from + 1) * PITCH);
    ctx.globalAlpha = REST;
    for (let r = from; r <= to; r++) for (let c = 0; c < this.cols; c++) this.dot(c, r);
  }

  private dot(c: number, r: number): void {
    this.ctx!.fillRect(this.xs[c], this.ys[r], this.size, this.size);
  }
}
