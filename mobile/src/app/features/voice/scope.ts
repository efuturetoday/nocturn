import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  OnDestroy,
  afterNextRender,
  inject,
  input,
  viewChild,
} from '@angular/core';
import { ScopeModel, type ScopeMode } from './scope-model';

/** The backing store is capped: past 2x a phone's extra pixels cost fill rate and show nothing. */
const MAX_DPR = 2;
/** How tall a held bar is against the same level live. */
const HELD_SCALE = 0.45;
/** The thinking tick: 2px wide, this tall, on the centre line. */
const TICK_HEIGHT = 10;
/** Colours come from tokens; they are read again this often, so a theme switch reaches the canvas. */
const STYLE_EVERY_MS = 1000;

/** The values of the component tokens the canvas needs, read from the host's computed style. */
interface ScopeStyle {
  bar: number;
  gap: number;
  /** The live scope's height: the reference a bar's level is a share of, held or not. */
  full: number;
  fadeMin: number;
  color: string;
  held: string;
  cursor: string;
}

function readStyle(host: HTMLElement): ScopeStyle {
  const cs = getComputedStyle(host);
  const px = (name: string, fallback: number): number => parseFloat(cs.getPropertyValue(name)) || fallback;
  const fadeMin = parseFloat(cs.getPropertyValue('--n-scope-fade-min'));
  return {
    bar: px('--n-scope-bar', 3),
    gap: px('--n-scope-gap', 2),
    full: px('--n-scope-height', 210),
    fadeMin: Number.isFinite(fadeMin) ? fadeMin : 0.35,
    color: cs.getPropertyValue('--n-scope-color').trim(),
    held: cs.getPropertyValue('--n-scope-held-color').trim(),
    cursor: cs.getPropertyValue('--n-scope-cursor').trim(),
  };
}

/**
 * Draws one frame: as many of the newest bars as fit, right-aligned against the "now" line, mirrored
 * about the centre, 2px at the floor and the live scope's full height at 0 dB. Opacity falls
 * linearly from 1 at the right to `fadeMin` at the left; no easing, no glow.
 */
export function drawScope(
  ctx: CanvasRenderingContext2D,
  model: ScopeModel,
  style: ScopeStyle,
  width: number,
  height: number,
): void {
  ctx.clearRect(0, 0, width, height);
  const pitch = style.bar + style.gap;
  // The newest bar ends one gap short of the cursor at the right edge.
  const n = Math.max(1, Math.floor(width / pitch));
  const right = width - style.gap;
  const mid = height / 2;
  const held = model.mode === 'held';
  const scale = held ? HELD_SCALE : 1;
  ctx.fillStyle = held ? style.held : style.color;
  for (let age = 0; age < n; age++) {
    const x = right - (age + 1) * pitch + style.gap;
    const h = Math.min(height, (2 + model.at(age) * (style.full - 2)) * scale);
    ctx.globalAlpha = n === 1 ? 1 : 1 - (1 - style.fadeMin) * (age / (n - 1));
    ctx.fillRect(x, mid - h / 2, style.bar, h);
  }
  ctx.globalAlpha = 1;
  const tick = model.tick;
  if (tick !== null) {
    ctx.fillStyle = style.cursor;
    ctx.fillRect(Math.round(tick * (right - 2)), mid - TICK_HEIGHT / 2, 2, TICK_HEIGHT);
  }
}

/**
 * The voice screen's scope trace (a-spec, section 3), on a canvas sized in device pixels. A
 * requestAnimationFrame loop steps the model by the real time since the last frame, so it shifts at
 * the same pace at any frame rate, and redraws only when something changed. The hairlines, the
 * dashed centre line and the "now" cursor are CSS around the canvas.
 *
 * `source` is read once per bar: the level of the window that just ended, 0 to 1 (the service's
 * microphone or loudspeaker window, see `VoiceService.windowLevel`). The host's tokens are a-spec's
 * `n-scope` row; `held` (waiting) shrinks it and turns the cursor amber.
 */
@Component({
  selector: 'n-scope',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `<canvas #canvas></canvas><span class="now"></span>`,
  styleUrl: './scope.scss',
  host: {
    '[class.held]': "mode() === 'held'",
    'aria-hidden': 'true',
  },
})
export class NScope implements OnDestroy {
  readonly mode = input.required<ScopeMode>();
  readonly source = input.required<() => number>();

  private readonly canvas = viewChild.required<ElementRef<HTMLCanvasElement>>('canvas');
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly model = new ScopeModel();
  private raf = 0;
  private last = 0;
  private styleAt = 0;
  private style: ScopeStyle | null = null;
  private width = 0;
  private height = 0;
  private dpr = 1;
  private dirty = true;
  private observer: ResizeObserver | null = null;

  constructor() {
    afterNextRender(() => {
      const el = this.canvas().nativeElement;
      const ctx = el.getContext('2d');
      if (!ctx) return;
      this.observer = new ResizeObserver(() => this.resize(el));
      this.observer.observe(el);
      this.resize(el);
      this.last = performance.now();
      const frame = (now: number): void => {
        const dt = now - this.last;
        this.last = now;
        if (now >= this.styleAt) {
          this.style = readStyle(this.host.nativeElement);
          this.styleAt = now + STYLE_EVERY_MS;
          this.dirty = true;
        }
        if (this.model.step(dt, this.mode(), this.source())) this.dirty = true;
        if (this.dirty && this.style && this.width > 0) {
          ctx.setTransform(this.dpr, 0, 0, this.dpr, 0, 0);
          drawScope(ctx, this.model, this.style, this.width, this.height);
          this.dirty = false;
        }
        this.raf = requestAnimationFrame(frame);
      };
      this.raf = requestAnimationFrame(frame);
    });
  }

  private resize(el: HTMLCanvasElement): void {
    this.width = el.clientWidth;
    this.height = el.clientHeight;
    this.dpr = Math.min(MAX_DPR, window.devicePixelRatio || 1);
    const w = Math.max(1, Math.round(this.width * this.dpr));
    const h = Math.max(1, Math.round(this.height * this.dpr));
    if (el.width !== w || el.height !== h) {
      el.width = w;
      el.height = h;
    }
    this.dirty = true;
  }

  ngOnDestroy(): void {
    cancelAnimationFrame(this.raf);
    this.observer?.disconnect();
  }
}
