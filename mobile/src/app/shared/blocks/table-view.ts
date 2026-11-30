import { ChangeDetectionStrategy, Component, booleanAttribute, computed, input } from '@angular/core';
import type { WidgetSize } from '../../core/protocol/nocturn-protocol';
import { BlockProblem } from './problem';
import type { BlockRenderer, SaveOption } from './renderer';
import { copyText, download, fileName } from './save';
import { cellText, parseTable, toCsv, type TableData } from './table-data';

/**
 * A table block's renderer: the rows as a table of text between hairlines, numbers right-aligned in
 * Mono, the header sticky while the rows scroll. Every cell is interpolated text, never markup.
 * Saves as CSV.
 */
@Component({
  selector: 'app-table-view',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [BlockProblem],
  template: `
    @let t = parsed();
    @if (t.table; as table) {
      <div class="scroll" tabindex="0" [attr.aria-label]="label()">
        <table>
          <thead>
            <tr>
              @for (c of table.columns; track $index) {
                <th scope="col" [class.num]="table.numeric[$index]">{{ c }}</th>
              }
            </tr>
          </thead>
          <tbody>
            @for (row of table.rows; track $index) {
              <tr>
                @for (cell of row; track $index) {
                  <td [class.num]="table.numeric[$index]">{{ text(cell) }}</td>
                }
              </tr>
            }
          </tbody>
        </table>
      </div>
      <div class="count">
        {{ table.rows.length }} {{ table.rows.length === 1 ? 'row' : 'rows' }} · {{ table.columns.length }}
        {{ table.columns.length === 1 ? 'column' : 'columns' }}
      </div>
    } @else {
      <app-block-problem [text]="'Could not draw this table: ' + t.problem" />
    }
  `,
  styleUrl: './table-view.scss',
  host: { '[class.full]': 'full()' },
})
export class TableView implements BlockRenderer {
  readonly body = input.required<string>();
  readonly label = input('');
  readonly full = input(false, { transform: booleanAttribute });
  /** Drawn alike in a cell of a panel. */
  readonly compact = input<WidgetSize | null>(null);

  /** The table, or why the body is not one. */
  protected readonly parsed = computed<{ table: TableData | null; problem: string }>(() => {
    try {
      return { table: parseTable(this.body()), problem: '' };
    } catch (e) {
      return { table: null, problem: e instanceof Error ? e.message : String(e) };
    }
  });

  protected text = cellText;

  saveOptions(): SaveOption[] {
    const table = this.parsed().table;
    if (!table) return [];
    const csv = toCsv(table);
    return [
      { text: 'Download CSV', handler: () => void download(fileName(this.label(), 'table', 'csv'), 'text/csv', csv) },
      { text: 'Copy as CSV', handler: () => void copyText(csv) },
    ];
  }
}
