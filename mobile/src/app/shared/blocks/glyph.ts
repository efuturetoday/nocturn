import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { NgTemplateOutlet } from '@angular/common';
import { LucideDynamicIcon } from '@lucide/angular';
import { ambienceOf } from './ambiences';
import { BlockAmbience } from './ambient';
import { glyphOf } from './glyphs';

/**
 * A glance's glyph (`Decor.glyph`): a line drawing from its registry (`GLYPHS`) in ink, 1.5px at any
 * size, with an LED in its corner where the glyph means "look". Where its block has an ambience, the
 * glyph is also the key that shows it again (a tap plays it from the start); a tap on it is never the
 * cell's drill-in. A name this app does not know draws nothing.
 */
@Component({
  selector: 'app-glyph',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NgTemplateOutlet, LucideDynamicIcon],
  template: `
    @if (kind(); as g) {
      @if (again(); as words) {
        <button type="button" class="again" [attr.aria-label]="words" (click)="replay($event)">
          <ng-container [ngTemplateOutlet]="drawing" />
        </button>
      } @else {
        <span class="still" role="img" [attr.aria-label]="g.label">
          <ng-container [ngTemplateOutlet]="drawing" />
        </span>
      }
      <ng-template #drawing>
        <svg [lucideIcon]="g.icon" [size]="size()" [strokeWidth]="1.5" [absoluteStrokeWidth]="true" aria-hidden="true">
          @if (g.led) {
            <rect class="led" [class]="g.led" x="18.5" y="1.5" width="4" height="4" />
          }
        </svg>
      </ng-template>
    }
  `,
  styleUrl: './glyph.scss',
})
export class GlyphView {
  /** The glyph's name, as the model carries it. */
  readonly name = input<string | undefined>(undefined);
  /** Its side in px: 24 to 48 reads well. */
  readonly size = input(32);

  protected readonly kind = computed(() => glyphOf(this.name()));
  private readonly ambience = inject(BlockAmbience, { optional: true });
  /** What the key says, when there is an ambience to show again. */
  protected readonly again = computed(() => {
    const a = ambienceOf(this.ambience?.present());
    const g = this.kind();
    return a && g ? `${g.label}: show the ${a.label} again` : '';
  });

  protected replay(e: Event): void {
    e.stopPropagation();
    this.ambience?.replay();
  }
}
