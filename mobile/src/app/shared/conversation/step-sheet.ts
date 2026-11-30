import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { NSheet } from '../ui';
import { ToolFrameComponent } from './tool-frame';
import type { StepLine } from './steps';

/**
 * A log line's detail: every call the line covers as an accordion of its input and output, nested
 * calls indented under the call that made them, and the turn's thinking above them, which is where
 * it stays reachable once the answer has folded it away. Shown inside the sheet the
 * message opens (`ion-modal`, `sheetOptions`): as tall as its content.
 */
@Component({
  selector: 'app-step-sheet',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NSheet, ToolFrameComponent],
  // As tall as what it shows, as every sheet is: the modal's page scrolls past 90% of the screen
  // (4-ionic-parts.css, n-sheet), so there is no ion-content of its own.
  template: `
    <n-sheet [label]="label()" [heading]="line().text" dismissLabel="Close" (dismiss)="closed.emit()">
      @if (thinking()) {
        <section class="thinking">
          <span class="cap">Thinking</span>
          <p>{{ thinking() }}</p>
        </section>
      }
      <div class="calls">
        @for (t of line().tools; track t.key) {
          <app-tool-frame [tool]="t" />
        }
      </div>
    </n-sheet>
  `,
  styleUrl: './step-sheet.scss',
})
export class StepSheetComponent {
  readonly line = input.required<StepLine>();
  readonly thinking = input('');
  readonly closed = output<void>();

  protected readonly label = computed(() => {
    const n = this.line().tools.length;
    return n === 1 ? 'Step' : `Steps · ${n}`;
  });
}
