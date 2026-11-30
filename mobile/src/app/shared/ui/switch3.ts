import { booleanAttribute, ChangeDetectionStrategy, Component, input, model } from '@angular/core';
import type { Cell } from './types';

const KEYS: readonly { value: Cell; label: string }[] = [
  { value: 'allow', label: 'Allow' },
  { value: 'ask', label: 'Ask' },
  { value: 'off', label: 'Off' },
];

/**
 * The three-way permission switch: ALLOW | ASK | OFF, each key 50 x 30 inside a 1px outline. The
 * chosen key lights: the fill, the text colour, and a 2px bar along its bottom in its state colour.
 * A permission lights, as a chosen cell of a selector does; only the primary button inverts.
 *
 * `value` is two-way (`[(value)]`); null means nothing is set here (the cell is inherited).
 * `unavailable` lists keys that cannot be chosen (Allow on a tool that has targets).
 */
@Component({
  selector: 'n-switch3',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @for (k of keys; track k.value) {
      <button
        type="button"
        role="radio"
        [class]="k.value"
        [class.on]="value() === k.value"
        [attr.aria-checked]="value() === k.value"
        [disabled]="disabled() || unavailable().includes(k.value)"
        (click)="value.set(k.value)"
      >
        {{ k.label }}
      </button>
    }
  `,
  styleUrl: './switch3.scss',
  host: { role: 'radiogroup', '[attr.aria-label]': 'label()' },
})
export class NSwitch3 {
  readonly value = model<Cell | null>(null);
  readonly disabled = input(false, { transform: booleanAttribute });
  readonly unavailable = input<readonly Cell[]>([]);
  /** What the switch decides, for assistive technology ("Chat on http_read"). */
  readonly label = input<string>('Permission');
  protected readonly keys = KEYS;
}
