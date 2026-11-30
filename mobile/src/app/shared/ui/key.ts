import { ChangeDetectionStrategy, Component, input } from '@angular/core';

/**
 * A key: a 36px square with a 1px outline holding an icon (the composer's +, dictate, voice) or a
 * short cap label (`STANDARD · MEDIUM ▾`, which widens to fit).
 *
 * - `inverted`: the one filled key of a group (voice, END);
 * - `lit`: pressed or active (outline in text);
 * - `bare`: no outline, 44px, for the icons of a header.
 */
@Component({
  selector: 'button[n-key], a[n-key]',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: '<ng-content />',
  styleUrl: './key.scss',
  host: { '[class]': 'tone()' },
})
export class NKey {
  readonly tone = input<'plain' | 'inverted' | 'lit' | 'bare'>('plain');
}
