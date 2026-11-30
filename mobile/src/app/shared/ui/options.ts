import { ChangeDetectionStrategy, Component, input, model } from '@angular/core';
import type { Choice } from './types';

/**
 * The option list (the model sheet): rows of a 14px square box, filled with an 8px square when
 * chosen, the name in cap and a sub-line. One choice; `value` is two-way.
 */
@Component({
  selector: 'n-options',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @for (o of options(); track o.value) {
      <button
        type="button"
        role="radio"
        [class.on]="value() === o.value"
        [attr.aria-checked]="value() === o.value"
        [disabled]="o.locked"
        (click)="value.set(o.value)"
      >
        <span class="box" aria-hidden="true"></span>
        <span class="text">
          <span class="name" [class.ident]="o.ident">{{ o.label }}</span>
          @if (o.sub) {
            <span class="sub">{{ o.sub }}</span>
          }
        </span>
      </button>
    }
  `,
  styleUrl: './options.scss',
  host: { role: 'radiogroup', '[attr.aria-label]': 'label()' },
})
export class NOptions {
  readonly options = input.required<readonly Choice[]>();
  readonly value = model<string | null>(null);
  readonly label = input<string>();
}
