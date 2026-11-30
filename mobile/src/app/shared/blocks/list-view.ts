import { booleanAttribute, ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import type { ListModel, WidgetSize } from '../../core/protocol/nocturn-protocol';
import { readModel } from './model';
import { BlockProblem } from './problem';
import type { BlockRenderer, SaveOption } from './renderer';

/** How many rows a list shows in a panel's cell, by its size; elsewhere every row shows. */
export const CELL_ROWS: Readonly<Record<WidgetSize, number>> = { small: 3, wide: 3, tall: 8 };

/** A list block's renderer: rows between hairlines, the title in Sans with its subtitle, the trailing
    value in Mono at the right, a badge in cap before it. In a panel's cell, at most three rows show,
    eight when the cell is tall. */
@Component({
  selector: 'app-list-view',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [BlockProblem],
  template: `
    @if (read().problem; as p) {
      <app-block-problem [text]="'Could not draw this list: ' + p" />
    } @else {
      @for (item of shown(); track $index) {
        <div class="item">
          <div class="main">
            <span class="title">{{ item.title }}</span>
            @if (item.subtitle) {
              <span class="sub">{{ item.subtitle }}</span>
            }
          </div>
          @if (item.badge) {
            <span class="badge">{{ item.badge }}</span>
          }
          @if (item.trailing) {
            <span class="trailing">{{ item.trailing }}</span>
          }
        </div>
      } @empty {
        <p class="none">Nothing to list.</p>
      }
      @if (more()) {
        <div class="more">{{ more() }} more</div>
      }
    }
  `,
  styleUrl: './list-view.scss',
})
export class ListView implements BlockRenderer {
  readonly body = input.required<string>();
  readonly label = input('');
  readonly full = input(false, { transform: booleanAttribute });
  readonly compact = input<WidgetSize | null>(null);

  protected readonly read = computed(() => readModel<ListModel>(this.body()));
  private readonly items = computed(() => this.read().model?.items ?? []);
  protected readonly shown = computed(() => {
    const size = this.compact();
    return size ? this.items().slice(0, CELL_ROWS[size]) : this.items();
  });
  protected readonly more = computed(() => this.items().length - this.shown().length + (this.read().model?.more ?? 0));

  saveOptions(): SaveOption[] {
    return [];
  }
}
