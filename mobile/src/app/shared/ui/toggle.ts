import { booleanAttribute, ChangeDetectionStrategy, Component, input, model } from '@angular/core';

/**
 * The toggle: a 46 x 24 square track with a 16px square knob, and the cap word "on" or "off" beside
 * it. `checked` is two-way.
 */
@Component({
  selector: 'n-toggle',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <span class="word" aria-hidden="true">{{ checked() ? 'on' : 'off' }}</span>
    <button
      type="button"
      role="switch"
      [attr.aria-checked]="checked()"
      [attr.aria-label]="label()"
      [disabled]="disabled()"
      (click)="checked.set(!checked())"
    >
      <span class="knob"></span>
    </button>
  `,
  styleUrl: './toggle.scss',
  host: { '[class.on]': 'checked()' },
})
export class NToggle {
  readonly checked = model(false);
  readonly disabled = input(false, { transform: booleanAttribute });
  readonly label = input<string>();
}
