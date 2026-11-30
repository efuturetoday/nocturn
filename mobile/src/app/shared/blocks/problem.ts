import { ChangeDetectionStrategy, Component, input } from '@angular/core';

/** Why a block could not be drawn: a danger-outlined line with its LED, the reason as text. */
@Component({
  selector: 'app-block-problem',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `<i class="led" aria-hidden="true"></i><span>{{ text() }}</span>`,
  styleUrl: './problem.scss',
  host: { role: 'alert' },
})
export class BlockProblem {
  readonly text = input.required<string>();
}
