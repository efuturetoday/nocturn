import { booleanAttribute, ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { NLed } from './led';
import type { Signal } from './types';

/**
 * A log or tool line: Mono 12 between hairlines, `[key 44px] text [duration | REVIEW]`.
 *
 * The key is a short word (`OK`, `RUN`, `WAIT`, `DENY`, `ERR`) or a time (`dayKey` in
 * shared/time/words.ts: `07:02`, `Yest`); it never runs out of its column. A line in a state says so
 * with an LED before its key word (`state`: ask, danger, off), the only colour on the line; the word
 * stays in ink. A line keyed by a time puts its LED before the end word instead (`endState`: a run
 * that failed). A waiting line (`wait`) is an ask line that ends in a REVIEW key emitting `review`;
 * otherwise the duration, if any, sits at the end. Tapping the line itself opens its detail sheet:
 * bind `(click)` on the host, which is focusable for that. A line that only reads out (a history
 * entry, an error) is `still`: no button, no focus, nothing lights when it is pressed; `role` names
 * what it is instead, if anything (`alert`).
 */
@Component({
  selector: 'n-log-line',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NLed],
  template: `
    <span class="key">
      @if (led(); as l) {
        <n-led [state]="l" />
      }
      <span class="word">{{ key() }}</span>
    </span>
    <span class="text">{{ text() }}<ng-content /></span>
    @if (wait()) {
      <button type="button" class="review" (click)="$event.stopPropagation(); review.emit()">Review</button>
    } @else if (duration()) {
      <span class="duration">@if (endState(); as e) {<n-led [state]="e" />}{{ duration() }}</span>
    }
  `,
  styleUrl: './log-line.scss',
  host: {
    '[attr.role]': "role() ?? (still() ? null : 'button')",
    '[attr.tabindex]': "still() ? null : '0'",
    '[class.still]': 'still()',
    '[class.wait]': 'wait()',
    '[class.lit]': '!!led()',
  },
})
export class NLogLine {
  readonly key = input.required<string>();
  readonly text = input<string>('');
  readonly duration = input<string>();
  readonly wait = input(false, { transform: booleanAttribute });
  /** A readout, not a target: no button role, no focus, no pressed fill. */
  readonly still = input(false, { transform: booleanAttribute });
  /** The role, where a line is something else than a button (an error read out as an `alert`). */
  readonly role = input<string | null>(null);
  /** The line's state, said by an LED before the key: a failure (danger), a refusal (off). */
  readonly state = input<Signal | null>(null);
  /** The state of the end word, said by an LED before it (a run keyed by its time that failed). */
  readonly endState = input<Signal | null>(null);
  readonly review = output<void>();

  protected readonly led = computed<Signal | null>(() => this.state() ?? (this.wait() ? 'ask' : null));
}
