import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  Injectable,
  computed,
  effect,
  inject,
  input,
  signal,
  untracked,
} from '@angular/core';
import type { Ambient } from '../../core/protocol/nocturn-protocol';
import { type AmbientLayer, PLAY_MS, ambienceOf, raysMask, tileMask } from './ambiences';

/**
 * What one block's glyph and its ambience share (`app-block` provides one per block): which ambience
 * is drawn behind it, and a count of the times a person asked to see it again (a tap on the glyph).
 */
@Injectable()
export class BlockAmbience {
  readonly present = signal<Ambient | null>(null);
  readonly replays = signal(0);

  replay(): void {
    this.replays.update((n) => n + 1);
  }
}

function reducedMotion(): boolean {
  return typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches;
}

/**
 * An ambience behind a glance (rain, snow, a storm, the sun, fog): a quiet texture in ink drawn from
 * its registry line (`AMBIENCES`), CSS and SVG only, nothing painted per frame by script. It lies
 * under whatever its place draws after it, fading out towards the start of the line where the figure
 * stands, so the figure's ink never stands on it at full strength.
 *
 * It moves for as long as it is on screen (the owner's choice, an exception to the 5 s rule for
 * motion beside text, as the greeting's caret is), in cycles of `PLAY_MS` that end where they began;
 * a change of what it stands behind (`cue`) or a tap on its glyph (`replays`) starts it over. Off
 * screen nothing moves. Under reduced motion it is only the still frame, which is the same texture.
 */
@Component({
  selector: 'app-ambient',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (kind(); as k) {
      <!-- Drawn anew for every play, so its animations start from their first frame. -->
      @for (r of [run()]; track r) {
        @for (l of k.layers; track $index) {
          <div class="layer" [class.ease]="l.easing === 'ease'" [style]="layerStyle(l)"></div>
        }
        @if (k.rays) {
          <div class="rays" [style]="raysStyle()"></div>
        }
        @if (k.flash) {
          <div class="flash"></div>
        }
      }
    }
  `,
  styleUrl: './ambient.scss',
  host: { 'aria-hidden': 'true', '[class.play]': 'playing()', '[attr.data-ambient]': 'name()' },
})
export class AmbientView {
  /** Which ambience. */
  readonly name = input.required<Ambient>();
  /** What it stands behind (the block's body): a change plays it again. */
  readonly cue = input('');
  /** How often a person asked to see it again: a rise plays it again. */
  readonly replays = input(0);

  protected readonly kind = computed(() => ambienceOf(this.name()));
  protected readonly playing = signal(false);
  /** Counts the plays: each draws the layers anew. */
  protected readonly run = signal(0);
  private readonly visible = signal(typeof IntersectionObserver !== 'function');
  /** A play is owed: it came, changed or was asked for, and has not been seen moving yet. */
  private readonly owed = signal(true);

  constructor() {
    const host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
    let observer: IntersectionObserver | null = null;
    if (typeof IntersectionObserver === 'function') {
      observer = new IntersectionObserver((entries) => this.visible.set(entries.some((e) => e.isIntersecting)), {
        threshold: 0.25,
      });
      observer.observe(host);
    }
    inject(DestroyRef).onDestroy(() => {
      observer?.disconnect();
      this.stop();
    });

    // A changed value or a request owes a play; the first value is the appearance itself.
    let seen: { cue: string; replays: number } | null = null;
    effect(() => {
      const now = { cue: this.cue(), replays: this.replays() };
      if (seen && (now.cue !== seen.cue || now.replays !== seen.replays)) untracked(() => this.owed.set(true));
      seen = now;
    });
    effect(() => {
      const visible = this.visible();
      const owed = this.owed();
      untracked(() => {
        if (!visible) this.stop();
        else if (owed || !this.playing()) this.play();
      });
    });
  }

  /** Moves it from the start, until it leaves the screen; a play under way starts over. */
  private play(): void {
    this.owed.set(false);
    this.stop();
    if (reducedMotion()) return;
    this.run.update((n) => n + 1);
    this.playing.set(true);
  }

  private stop(): void {
    this.playing.set(false);
  }

  /** A layer's tile as a mask over ink, reaching as far past the cell as one play moves it, and the
      move and its timing for the play's animation. */
  protected layerStyle(l: AmbientLayer): Record<string, string> {
    const [dx, dy] = l.move;
    const mask = tileMask(l);
    const size = `${l.tile[0]}px ${l.tile[1]}px`;
    return {
      top: `${-Math.max(dy, 0)}px`,
      bottom: `${-Math.max(-dy, 0)}px`,
      left: `${-Math.max(dx, 0)}px`,
      right: `${-Math.max(-dx, 0)}px`,
      opacity: String(l.ink),
      'mask-image': mask,
      '-webkit-mask-image': mask,
      'mask-size': size,
      '-webkit-mask-size': size,
      '--n-ambient-dx': `${dx}px`,
      '--n-ambient-dy': `${dy}px`,
      'animation-duration': `${l.period}ms`,
      'animation-iteration-count': 'infinite',
    };
  }

  protected raysStyle(): Record<string, string> {
    const r = this.kind()?.rays;
    if (!r) return {};
    const mask = raysMask(r);
    const side = `${2 * r.long}px`;
    return {
      width: side,
      height: side,
      top: `${-r.long}px`,
      right: `${-r.long}px`,
      'mask-image': mask,
      '-webkit-mask-image': mask,
      '--n-ambient-turn': `${(2 * 360) / r.count}deg`,
      'animation-duration': `${PLAY_MS}ms`,
      'animation-iteration-count': 'infinite',
    };
  }
}
