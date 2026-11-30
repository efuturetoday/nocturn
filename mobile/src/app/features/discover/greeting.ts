import { ChangeDetectionStrategy, Component, Injectable, inject, signal } from '@angular/core';

/** The name the mark spells. greeting.scss counts its letters (seven), so it changes with them. */
export const NAME = 'nocturn';
/** The slogan: one quiet line under the mark. */
export const LEAD = 'Works through the night. Asks before it acts.';

/** Whether the mark has typed itself in since the app started: once a start, not on every return. */
@Injectable({ providedIn: 'root' })
export class GreetingMemory {
  typed = false;
}

function reducedMotion(): boolean {
  return typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches;
}

/**
 * The welcome screen's top: the mark (`nocturn` and a block caret, the app icon's mark) over the
 * slogan. On the app's first showing the name types itself in behind the caret and the words follow;
 * then the caret breathes slowly, as a resting machine's light does, for as long as the page shows
 * (the owner's choice, an exception to the 5 s rule for motion beside text). A tap on it wakes it: a
 * quick blink, then it breathes on. All of it is CSS on what is laid out from the start,
 * so nothing moves but the caret and the letters' ink, and nothing waits for it. Under reduced
 * motion it is the still mark. A screen reader reads the name and the words at once.
 */
@Component({
  selector: 'app-greeting',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '[class.typing]': 'typing()', '[class.still]': 'still' },
  template: `
    <h1>
      <span class="vh">{{ name }}</span>
      <span class="mark" aria-hidden="true">
        <span class="name">
          @for (letter of letters; track $index) {
            <span class="letter">{{ letter }}</span>
          }
        </span>
        <!-- Keyed by the count of wakes, so a wake is a new caret whose animations start again. -->
        @for (n of [wakes()]; track n) {
          <span class="caret" [class.wake]="n > 0" (click)="wake()"></span>
        }
      </span>
    </h1>
    <div class="words">
      <p class="lead">{{ lead }}</p>
    </div>
  `,
  styleUrl: './greeting.scss',
})
export class Greeting {
  protected readonly name = NAME;
  protected readonly letters = [...NAME];
  protected readonly lead = LEAD;

  /** Reduced motion at the start: the mark stands still, and a tap does nothing to it. */
  protected readonly still = reducedMotion();

  /** The name is typing itself in: the first showing since the app started, motion allowed. */
  protected readonly typing = signal(false);

  protected readonly wakes = signal(0);

  constructor() {
    const memory = inject(GreetingMemory);
    this.typing.set(!memory.typed && !this.still);
    memory.typed = true;
  }

  /** A tap on the caret: the name stands typed at once, and the caret blinks and breathes again. */
  protected wake(): void {
    if (this.still) return;
    this.typing.set(false);
    this.wakes.update((n) => n + 1);
  }
}
