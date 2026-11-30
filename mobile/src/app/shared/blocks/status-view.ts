import { booleanAttribute, ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import type { StatusModel, WidgetSize } from '../../core/protocol/nocturn-protocol';
import { NLed, type Signal } from '../ui';
import { GlyphView } from './glyph';
import { readModel } from './model';
import { BlockProblem } from './problem';
import type { BlockRenderer, SaveOption } from './renderer';
import { glyphSize } from './words';

/** The LED a status level lights, and whether it is hollow (nothing known). */
const LEVELS: Readonly<Record<string, { state: Signal | 'faint'; hollow: boolean }>> = {
  ok: { state: 'allow', hollow: false },
  info: { state: 'faint', hollow: true },
  warn: { state: 'ask', hollow: false },
  error: { state: 'danger', hollow: false },
  unknown: { state: 'off', hollow: true },
};

/** A status block's renderer: one state as a level, an LED in the level's colour, the headline in
    ink beside it, the detail under it. The words never take the colour (a-spec, principle 4). */
@Component({
  selector: 'app-status-view',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NLed, BlockProblem, GlyphView],
  template: `
    @if (read().problem; as p) {
      <app-block-problem [text]="'Could not draw this state: ' + p" />
    } @else {
      <div class="glance">
        <div class="text">
          <div class="line">
            <n-led [state]="led().state" [hollow]="led().hollow" />
            <span class="state" [class.compact]="compact() === 'small'">{{ m().label || m().state || '–' }}</span>
          </div>
          @if (m().detail) {
            <div class="detail">{{ m().detail }}</div>
          }
        </div>
        @if (m().glyph; as g) {
          <app-glyph [name]="g" [size]="glyphSize(compact())" />
        }
      </div>
    }
  `,
  styleUrl: './status-view.scss',
})
export class StatusView implements BlockRenderer {
  readonly body = input.required<string>();
  readonly label = input('');
  readonly full = input(false, { transform: booleanAttribute });
  readonly compact = input<WidgetSize | null>(null);

  protected readonly read = computed(() => readModel<StatusModel>(this.body()));
  protected readonly m = computed<StatusModel>(() => this.read().model ?? { level: 'unknown', state: '' });
  protected readonly led = computed(() => LEVELS[this.m().level] ?? LEVELS['unknown']);

  protected readonly glyphSize = glyphSize;

  saveOptions(): SaveOption[] {
    return [];
  }
}
