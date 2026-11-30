import { ChangeDetectionStrategy, Component } from '@angular/core';
import { LucidePlus } from '@lucide/angular';

/**
 * The one `+` of the app: whatever adds something shows this glyph, the lucide plus at the icon size
 * (`--n-size-icon`, 20px) with the icons' 1.5px stroke, in the ink of what holds it. It is a picture,
 * not a target: it stands in a bare key in a header (`<button n-key tone="bare">`, 44px), in the
 * composer's attach key, or in the kind column of an action row (`n-row action`, the whole row the
 * target), and each of those reaches `--n-size-target`.
 */
@Component({
  selector: 'n-plus',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [LucidePlus],
  template: '<svg lucidePlus [strokeWidth]="1.5" />',
  styleUrl: './plus.scss',
  host: { 'aria-hidden': 'true' },
})
export class NPlus {}
