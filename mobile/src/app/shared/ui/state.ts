import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { NButton } from './button';
import { NNote } from './note';

/**
 * What a list shows when it has no rows to show:
 *
 * - loading: flat skeleton bars in `rule`, 10px and 8px tall, no shimmer (`rows` pairs);
 * - empty: `[ 0 ]` in faint Mono, a cap title, and one sentence saying how something will appear;
 * - error: a danger-outlined block with an LED, what failed (`title`, then `text`) and a small
 *   TRY AGAIN button that emits `retry`.
 *
 * Offline is not a state of a list: it is the strip under the header.
 */
@Component({
  selector: 'n-state',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NNote, NButton],
  template: `
    @switch (kind()) {
      @case ('loading') {
        <div class="skeleton" role="progressbar" aria-label="Loading">
          @for (r of rowList(); track $index) {
            <div class="bars">
              <i class="a" [style.width.%]="r[0]"></i>
              <i class="b" [style.width.%]="r[1]"></i>
            </div>
          }
        </div>
      }
      @case ('empty') {
        <div class="empty">
          <div class="mark" aria-hidden="true">[ {{ count() }} ]</div>
          <div class="title">{{ title() }}</div>
          @if (text()) {
            <p class="text">{{ text() }}</p>
          }
          <ng-content />
        </div>
      }
      @case ('error') {
        <n-note tone="danger">
          <b>{{ title() }}</b>
          @if (text()) {
            {{ ' ' + text() }}
          }
          <div class="retry">
            <button n-button small type="button" (click)="retry.emit()">{{ retryLabel() }}</button>
          </div>
        </n-note>
      }
    }
  `,
  styleUrl: './state.scss',
})
export class NState {
  readonly kind = input.required<'loading' | 'empty' | 'error'>();
  readonly title = input<string>('');
  readonly text = input<string>();
  readonly count = input<string | number>(0);
  readonly rows = input(2);
  readonly retryLabel = input('Try again');
  readonly retry = output<void>();

  /** Widths in percent, varied so the skeleton reads as text rather than as a grid. */
  protected readonly rowList = computed(() =>
    Array.from(
      { length: this.rows() },
      (_, i) =>
        [
          [45, 78],
          [35, 66],
          [52, 84],
        ][i % 3],
    ),
  );
}
