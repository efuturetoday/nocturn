import { booleanAttribute, ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { LucideLock } from '@lucide/angular';
import { NLed } from './led';
import type { CellVariant, Signal } from './types';

/**
 * A state cell at a row's end: `[lock] ■ WORD [detail]`, a column 74px wide with the LED at its
 * left edge, so the LEDs of a list line up; the lock stands outside the column, left of it.
 *
 * - set: the LED filled in the state colour, the word in text;
 * - default: the LED hollow, the word faint (inherited or untouched);
 * - timed: as set, then the time left (`2h`) in Mono 400;
 * - locked: a 13px lock before the LED (always asks).
 *
 * The same cell says OK / DONE / ON / ONLINE / NOW (allow), WAITING (ask), IDLE / OFF (off, hollow)
 * and FAILED (danger). Set, default, timed and locked differ in shape as well as colour, so they are
 * told apart without colour.
 */
@Component({
  selector: 'n-led-cell',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NLed, LucideLock],
  template: `
    @if (variant() === 'locked') {
      <svg lucideLock [size]="13" class="lock" aria-hidden="true" />
    }
    <n-led [state]="state()" [hollow]="isHollow()" />
    <span class="word">{{ word() }}</span>
    @if (detail()) {
      <span class="detail">{{ detail() }}</span>
    }
  `,
  styleUrl: './led-cell.scss',
  host: {
    '[class.default]': "variant() === 'default'",
    '[attr.aria-label]': 'label()',
  },
})
export class NLedCell {
  readonly state = input.required<Signal>();
  readonly word = input.required<string>();
  readonly variant = input<CellVariant>('set');
  /** Timed: the time left ("2h"). Otherwise any short readout after the word. */
  readonly detail = input<string>();
  /** Draw the LED hollow even when set: IDLE and OFF read as hollow. */
  readonly hollow = input(false, { transform: booleanAttribute });

  protected readonly isHollow = computed(() => this.hollow() || this.variant() === 'default');
  protected readonly label = computed(() =>
    [
      this.variant() === 'locked' ? 'locked' : '',
      this.word(),
      this.variant() === 'default' ? 'default' : '',
      this.detail() ?? '',
    ]
      .filter(Boolean)
      .join(' '),
  );
}
