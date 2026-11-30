import { booleanAttribute, ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import type { StatModel, WidgetSize } from '../../core/protocol/nocturn-protocol';
import { GlyphView } from './glyph';
import { readModel } from './model';
import { BlockProblem } from './problem';
import type { BlockRenderer, SaveOption } from './renderer';
import { glyphSize, numberText, trendText } from './words';

/** A stat block's renderer: one number or word, large, with how it moved since the run before (an
    arrow and the change, in ink: a trend is no state) and what it is under it; its glyph, when it has
    one, at the line's end. */
@Component({
  selector: 'app-stat-view',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [BlockProblem, GlyphView],
  template: `
    @if (read().problem; as p) {
      <app-block-problem [text]="'Could not draw this stat: ' + p" />
    } @else {
      <div class="glance">
        <div class="text">
          @if (m().label) {
            <div class="label">{{ m().label }}</div>
          }
          <div class="value" [class.compact]="compact() === 'small'">
            <span class="figure">{{ value() }}</span>
            @if (m().unit) {
              <span class="unit">{{ m().unit }}</span>
            }
            @if (trend(); as t) {
              <span class="trend" [attr.aria-label]="t.aria">{{ t.text }}</span>
            }
          </div>
          @if (m().caption) {
            <div class="caption">{{ m().caption }}</div>
          }
        </div>
        @if (m().glyph; as g) {
          <app-glyph [name]="g" [size]="glyphSize(compact())" />
        }
      </div>
    }
  `,
  styleUrl: './stat-view.scss',
})
export class StatView implements BlockRenderer {
  readonly body = input.required<string>();
  readonly label = input('');
  readonly full = input(false, { transform: booleanAttribute });
  readonly compact = input<WidgetSize | null>(null);

  protected readonly read = computed(() => readModel<StatModel>(this.body()));
  protected readonly m = computed<StatModel>(() => this.read().model ?? { value: null });
  protected readonly value = computed(() => numberText(this.m().value));
  protected readonly trend = computed(() => trendText(this.m().trend));

  protected readonly glyphSize = glyphSize;

  saveOptions(): SaveOption[] {
    return [];
  }
}
