import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { LucideX } from '@lucide/angular';

/**
 * The clear key of a text field: a small quiet × in faint ink, no box, at the field's right edge, its
 * target 44px. Shown only while the field holds text (the field decides). A press does not take the
 * focus from the field (pointerdown is cancelled), so the caret stays where the owner was typing;
 * bind `(click)` to clear.
 *
 *     @if (value()) { <button n-clear type="button" (click)="clear()"></button> }
 */
@Component({
  selector: 'button[n-clear]',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [LucideX],
  template: '<svg lucideX [size]="14" [strokeWidth]="1.75" aria-hidden="true" />',
  styleUrl: './clear-key.scss',
  host: {
    '[attr.aria-label]': 'label()',
    '(pointerdown)': '$event.preventDefault()',
    '(mousedown)': '$event.preventDefault()',
  },
})
export class NClearKey {
  /** What it clears, for a screen reader ("Clear the search"). */
  readonly label = input('Clear');
}
