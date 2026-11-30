import { booleanAttribute, ChangeDetectionStrategy, Component, OnDestroy, input, output, signal } from '@angular/core';
import { Capacitor } from '@capacitor/core';
import { Haptics, ImpactStyle } from '@capacitor/haptics';

/** How long an allow must be held. Deny beside it is a plain tap (`n-answer`). */
export const HOLD_MS = 1500;

/**
 * Hold to allow: a primary button that commits only after it has been held for the whole hold time.
 *
 * While held, the allow colour fills the button from left to right, its whole height, over the hold
 * time; the label stays on top in the allow colour's ink. Letting go early empties it at once and
 * commits nothing; reaching 100% emits `held` with a medium haptic. The label
 * never changes. Space and Enter hold it from a keyboard the same way.
 *
 * The commit is a timer armed on contact, so it fires after `duration` ms of real contact and never
 * sooner, however the bar's animation is throttled. Dragging off cancels for a mouse only: a touch
 * pointer is captured by the element it went down on, so sliding a finger away still counts as
 * contact until it lifts.
 */
@Component({
  selector: 'n-hold-button',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <button
      type="button"
      [disabled]="disabled()"
      [class.holding]="holding()"
      (pointerdown)="start($event)"
      (pointerup)="cancel()"
      (pointercancel)="cancel()"
      (pointerleave)="leave($event)"
      (keydown.space)="key($event)"
      (keydown.enter)="key($event)"
      (keyup.space)="cancel()"
      (keyup.enter)="cancel()"
      (blur)="cancel()"
      (contextmenu)="$event.preventDefault()"
    >
      <i class="bar" aria-hidden="true"></i>
      <span class="label">{{ label() }}</span>
    </button>
  `,
  styleUrl: './hold-button.scss',
  host: {
    '[style.--n-hold-duration]': 'duration() + "ms"',
  },
})
export class NHoldButton implements OnDestroy {
  readonly label = input('Hold to allow');
  readonly duration = input(HOLD_MS);
  readonly disabled = input(false, { transform: booleanAttribute });
  /** The whole hold time has passed with contact. */
  readonly held = output<void>();

  protected readonly holding = signal(false);
  private timer?: ReturnType<typeof setTimeout>;

  ngOnDestroy(): void {
    this.cancel();
  }

  protected start(event: PointerEvent): void {
    if (event.button !== 0) return;
    event.preventDefault();
    this.arm();
  }

  protected key(event: Event): void {
    event.preventDefault();
    if ((event as KeyboardEvent).repeat || this.holding()) return;
    this.arm();
  }

  protected leave(event: PointerEvent): void {
    if (event.pointerType === 'mouse') this.cancel();
  }

  protected cancel(): void {
    clearTimeout(this.timer);
    this.timer = undefined;
    this.holding.set(false);
  }

  private arm(): void {
    if (this.disabled()) return;
    this.cancel();
    this.holding.set(true);
    this.timer = setTimeout(() => {
      this.cancel();
      void buzz();
      this.held.emit();
    }, this.duration());
  }
}

async function buzz(): Promise<void> {
  if (!Capacitor.isNativePlatform()) return;
  try {
    await Haptics.impact({ style: ImpactStyle.Medium });
  } catch {
    // A phone without a haptic engine allows all the same.
  }
}
