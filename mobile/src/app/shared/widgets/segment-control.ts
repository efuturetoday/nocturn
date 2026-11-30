import { booleanAttribute, ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import type { ChoiceModel } from '../../core/protocol/nocturn-protocol';
import { NSelect, type Choice } from '../ui';
import type { UseControl, BlockControlRenderer } from './renderer';

/** A few options side by side (hours or days, E5 or diesel): the small square selector, the chosen
    cell lit. Choosing sends the value; the widget's next update lights it. */
@Component({
  selector: 'app-widget-segment',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NSelect],
  template: `
    <n-select
      size="sm"
      [options]="choices()"
      [value]="m().selected"
      [label]="m().label || m().param"
      (valueChange)="choose($event)"
    />
  `,
  styleUrl: './control.scss',
})
export class SegmentControl implements BlockControlRenderer {
  readonly model = input<unknown>();
  readonly disabled = input(false, { transform: booleanAttribute });
  readonly use = input.required<UseControl>();

  protected readonly m = computed(() => (this.model() ?? { param: '', options: [], selected: '' }) as ChoiceModel);
  protected readonly choices = computed<Choice[]>(() =>
    this.m().options.map((o) => ({ value: o.value, label: o.label || o.value, locked: this.disabled() })),
  );

  protected choose(value: string | null): void {
    if (value !== null && value !== this.m().selected && !this.disabled()) this.use()({ value });
  }
}
