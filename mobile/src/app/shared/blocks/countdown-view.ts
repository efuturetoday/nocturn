import {
  booleanAttribute,
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  inject,
  input,
  signal,
} from '@angular/core';
import type { CountdownModel, WidgetSize } from '../../core/protocol/nocturn-protocol';
import { GlyphView } from './glyph';
import { readModel } from './model';
import { BlockProblem } from './problem';
import type { BlockRenderer, SaveOption } from './renderer';
import { clockText, glyphSize, untilText } from './words';

/** A countdown block's renderer: the time left until a moment, counted down on the device from `at`
    (the model's `seconds` is how far it was when the daemon made it), with the moment beside it. */
@Component({
  selector: 'app-countdown-view',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [BlockProblem, GlyphView],
  template: `
    @if (read().problem; as p) {
      <app-block-problem [text]="'Could not draw this countdown: ' + p" />
    } @else {
      <div class="glance">
        <div class="text">
          @if (m().label) {
            <div class="label">{{ m().label }}</div>
          }
          <div class="value" [class.compact]="compact() === 'small'">
            <span class="figure">{{ left() }}</span>
            @if (at()) {
              <span class="at">{{ at() }}</span>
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
export class CountdownView implements BlockRenderer {
  readonly body = input.required<string>();
  readonly label = input('');
  readonly full = input(false, { transform: booleanAttribute });
  readonly compact = input<WidgetSize | null>(null);

  /** The clock, ticked every ten seconds: a countdown in minutes needs no more. */
  private readonly now = signal(Date.now());
  protected readonly read = computed(() => readModel<CountdownModel>(this.body()));
  /** When the frame arrived, for a model without `at`. */
  private readonly made = computed(() => {
    this.body();
    return Date.now();
  });

  protected readonly m = computed<CountdownModel>(() => this.read().model ?? { seconds: 0 });
  protected readonly at = computed(() => clockText(this.m().at));
  protected readonly left = computed(() => {
    const m = this.m();
    const target = m.at ? new Date(m.at).getTime() : this.made() + m.seconds * 1000;
    return untilText((target - this.now()) / 1000);
  });

  constructor() {
    const h = setInterval(() => this.now.set(Date.now()), 10_000);
    inject(DestroyRef).onDestroy(() => clearInterval(h));
  }

  protected readonly glyphSize = glyphSize;

  saveOptions(): SaveOption[] {
    return [];
  }
}
