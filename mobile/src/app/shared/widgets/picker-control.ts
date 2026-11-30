import { booleanAttribute, ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { ActionSheetController } from '@ionic/angular/standalone';
import type { ChoiceModel } from '../../core/protocol/nocturn-protocol';
import type { UseControl, BlockControlRenderer } from './renderer';

/** A longer list, or the household's places: a key that reads `PLACE home ▾` and opens the options
    as an action sheet, the chosen one marked. */
@Component({
  selector: 'app-widget-picker',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <button
      type="button"
      class="pick"
      [disabled]="disabled() || !m().options.length"
      [attr.aria-label]="(m().label || m().param) + ': ' + selectedLabel()"
      (click)="open()"
    >
      <span class="what">{{ m().label || m().param }}</span>
      <span class="chosen">{{ selectedLabel() }}</span>
      <span class="caret" aria-hidden="true">▾</span>
    </button>
  `,
  styleUrl: './control.scss',
})
export class PickerControl implements BlockControlRenderer {
  readonly model = input<unknown>();
  readonly disabled = input(false, { transform: booleanAttribute });
  readonly use = input.required<UseControl>();

  private readonly sheets = inject(ActionSheetController);

  protected readonly m = computed(() => (this.model() ?? { param: '', options: [], selected: '' }) as ChoiceModel);
  protected readonly selectedLabel = computed(() => {
    const m = this.m();
    return m.options.find((o) => o.value === m.selected)?.label || m.selected || '–';
  });

  protected async open(): Promise<void> {
    const m = this.m();
    const sheet = await this.sheets.create({
      cssClass: 'n-overlay',
      header: m.label || m.param,
      buttons: [
        ...m.options.map((o) => ({
          text: (o.value === m.selected ? '■ ' : '') + (o.label || o.value),
          handler: () => {
            if (o.value !== m.selected) this.use()({ value: o.value });
          },
        })),
        { text: 'Cancel', role: 'cancel' },
      ],
    });
    await sheet.present();
  }
}
