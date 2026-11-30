import { booleanAttribute, ChangeDetectionStrategy, Component, input } from '@angular/core';

export type ButtonKind = 'primary' | 'secondary' | 'destructive' | 'amber';

/**
 * A button: 50px tall, a 1px outline, Mono 600 caps.
 *
 * - primary: inverted, at most one per screen;
 * - secondary: the outline (default);
 * - destructive: danger text in a danger outline; as the small key at the end of a row that says
 *   what goes ("Remove from main" … REMOVE), and its question is `confirmDestructive`;
 * - amber: an amber outline, for "go answer this" (REVIEW, SIGN IN);
 * - `small`: 32px, the single action of a row.
 *
 * On a native `<button>` or `<a>`: `<button n-button kind="primary">Run now</button>`. `block`
 * fills the width; `grow` sets the share in a row of buttons (Cancel 1 : the primary 1.6).
 */
@Component({
  selector: 'button[n-button], a[n-button]',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: '<ng-content />',
  styleUrl: './button.scss',
  host: {
    '[class]': 'kind()',
    '[class.small]': 'small()',
    '[class.block]': 'block()',
    '[style.flex-grow]': 'grow()',
    '[style.flex-basis.px]': 'grow() === null ? null : 0',
  },
})
export class NButton {
  readonly kind = input<ButtonKind>('secondary');
  readonly small = input(false, { transform: booleanAttribute });
  readonly block = input(false, { transform: booleanAttribute });
  readonly grow = input<number | null>(null);
}
