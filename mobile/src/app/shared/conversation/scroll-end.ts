import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  afterNextRender,
  booleanAttribute,
  effect,
  inject,
  input,
  signal,
  untracked,
} from '@angular/core';
import type { IonContent } from '@ionic/angular/standalone';
import { LucideChevronDown } from '@lucide/angular';
import { KeyboardService } from '../../core/services/keyboard.service';
import { NKey, NLed } from '../ui';
import { ScrollFollow, type ScrollMetrics } from './scroll-follow';

/**
 * The end of a conversation: keeps it following its newest message while the reader is there, and
 * offers the way back down when they are not. `ScrollFollow` decides; this does what it says.
 *
 * Put it in the conversation's `ion-content` as `slot="fixed"`, given that content and the element
 * that grows as messages arrive (`track`). It listens to the scroll passively and to the size of
 * `track` and of the window (a ResizeObserver: at most once a frame, after layout, so a streamed
 * answer costs one scroll a frame however many tokens arrive in it). The keyboard's room is a size
 * change too, through KeyboardService.
 *
 * The key is a 36px `n-key` on the surface (44px target) at the column's right edge, above the
 * composer and above the keyboard while it is up; an LED in `text` on it says something arrived
 * during an answer. It stays mounted and only fades, so it never reflows the scroll it sits on.
 * A tap goes to the end smoothly, at once under reduced motion.
 */
@Component({
  selector: 'app-scroll-end',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NKey, NLed, LucideChevronDown],
  template: `
    <button n-key type="button" class="key" aria-label="Scroll to the newest message" (click)="jump()">
      <svg lucideChevronDown [size]="20" />
      @if (fresh()) {
        <n-led class="new" state="text" />
      }
    </button>
  `,
  styleUrl: './scroll-end.scss',
  host: {
    '[class.shown]': 'shown()',
    '[attr.inert]': 'shown() ? null : ""',
  },
})
export class ScrollEnd {
  /** The conversation's ion-content. */
  readonly content = input.required<IonContent>();
  /** What grows as messages arrive: the transcript's column. */
  readonly track = input.required<HTMLElement>();
  /** An answer is running: what arrives meanwhile lights the key's LED. */
  readonly live = input(false, { transform: booleanAttribute });
  /** A chat opens at its end and follows from there; a page with the conversation below its own
      content (a work item) opens at its top and follows only once the reader reaches the end. */
  readonly start = input<'end' | 'top'>('end');

  protected readonly shown = signal(false);
  protected readonly fresh = signal(false);

  private follow: ScrollFollow | null = null;
  private el: HTMLElement | null = null;

  constructor() {
    const destroy = inject(DestroyRef);
    const kb = inject(KeyboardService);
    afterNextRender(async () => {
      this.follow = new ScrollFollow(untracked(this.start) === 'end');
      const el = await untracked(this.content).getScrollElement();
      this.el = el;
      const onScroll = (): void => {
        this.follow?.scrolled(this.metrics());
        this.publish();
      };
      el.addEventListener('scroll', onScroll, { passive: true });
      // Absent in a DOM without layout (the unit tests' jsdom), where nothing grows anyway.
      const sizes = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(() => this.grew());
      sizes?.observe(el);
      sizes?.observe(untracked(this.track));
      destroy.onDestroy(() => {
        el.removeEventListener('scroll', onScroll);
        sizes?.disconnect();
      });
      this.follow.scrolled(this.metrics());
      this.grew();
    });
    // The keyboard opening grows the content's bottom padding (the composer rides up over it): no
    // size the observer sees changes, so it counts as growth here.
    effect(() => {
      kb.height();
      untracked(() => requestAnimationFrame(() => this.grew()));
    });
  }

  /** Follow again and land on the newest message at once (a chat shown again). */
  pin(): void {
    this.follow?.pin();
    this.toEnd('auto');
  }

  protected jump(): void {
    this.follow?.pin();
    const reduced = matchMedia('(prefers-reduced-motion: reduce)').matches;
    this.toEnd(reduced ? 'auto' : 'smooth');
  }

  private grew(): void {
    if (!this.follow || !this.el) return;
    if (this.follow.grew(this.metrics(), untracked(this.live))) this.toEnd('auto');
    this.publish();
  }

  private toEnd(behavior: ScrollBehavior): void {
    this.el?.scrollTo({ top: this.el.scrollHeight, behavior });
  }

  private metrics(): ScrollMetrics {
    const el = this.el!;
    return { top: el.scrollTop, height: el.scrollHeight, viewport: el.clientHeight };
  }

  private publish(): void {
    this.shown.set(!!this.follow?.shown);
    this.fresh.set(!!this.follow?.fresh);
  }
}
