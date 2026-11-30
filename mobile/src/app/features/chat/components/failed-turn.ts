import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { NLogLine } from '../../../shared/ui';

/**
 * The end of a transcript whose last turn failed: an ERR log line with the reason in words, and
 * the two things to do about it. RETRY runs the failed turn again on the owner's message; MODEL
 * opens the model sheet, offered when the model or its endpoint is what failed. Typing the next
 * message works as well: the composer is not held by a failure.
 */
@Component({
  selector: 'app-failed-turn',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NLogLine],
  template: `
    <n-log-line still key="Err" state="danger" [text]="reason()" role="alert" />
    <div class="acts">
      @if (canRetry()) {
        <button type="button" class="act retry" (click)="retry.emit()">Retry</button>
      }
      @if (model()) {
        <button type="button" class="act" (click)="chooseModel.emit()">Model</button>
      }
    </div>
  `,
  styleUrl: './failed-turn.scss',
})
export class FailedTurnComponent {
  readonly reason = input.required<string>();
  readonly canRetry = input(true);
  readonly model = input(false);
  readonly retry = output<void>();
  readonly chooseModel = output<void>();
}
