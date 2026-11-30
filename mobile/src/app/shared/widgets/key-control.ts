import { booleanAttribute, ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { AlertController } from '@ionic/angular/standalone';
import type { ActionModel, DrillModel } from '../../core/protocol/nocturn-protocol';
import { confirmDestructive } from '../ui';
import type { UseControl, BlockControlRenderer } from './renderer';

/** A drill-in: a key with its label that opens the detail (the block's shell shows the answer in a sheet). */
@Component({
  selector: 'app-widget-drill',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `<button type="button" class="key" [disabled]="disabled()" (click)="use()()">{{ m().label }}</button>`,
  styleUrl: './control.scss',
})
export class DrillControl implements BlockControlRenderer {
  readonly model = input<unknown>();
  readonly disabled = input(false, { transform: booleanAttribute });
  readonly use = input.required<UseControl>();

  protected readonly m = computed(() => (this.model() ?? { label: '' }) as DrillModel);
}

/** An action key: a call a person sets off ("refresh the parcel", "open the garage"). It asks first
    when the widget says to, a destructive one as every destructive question is asked; the call
    itself is decided in the widget's column, and an Ask there asks the person who pressed it. */
@Component({
  selector: 'app-widget-action',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <button type="button" class="key" [class.destructive]="m().destructive" [disabled]="disabled()" (click)="press()">
      {{ m().label }}
    </button>
  `,
  styleUrl: './control.scss',
})
export class ActionControl implements BlockControlRenderer {
  readonly model = input<unknown>();
  readonly disabled = input(false, { transform: booleanAttribute });
  readonly use = input.required<UseControl>();

  private readonly alerts = inject(AlertController);
  protected readonly m = computed(() => (this.model() ?? { label: '' }) as ActionModel);

  protected async press(): Promise<void> {
    const m = this.m();
    if (m.confirm || m.destructive) {
      const yes = await confirmDestructive(this.alerts, {
        header: m.label,
        message: m.confirm || 'This calls a tool that changes something.',
        confirm: m.label,
      });
      if (!yes) return;
    }
    this.use()();
  }
}
