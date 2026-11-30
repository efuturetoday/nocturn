import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { NgTemplateOutlet } from '@angular/common';
import { LucideDynamicIcon } from '@lucide/angular';
import { ambienceOf } from './ambiences';
import { BlockAmbience } from './ambient';
import { glyphIcon, glyphLabel } from './glyphs';

/**
 * A glance's glyph (`Decor.glyph`): a Lucide icon by name, loaded when first named (glyphs.ts), in ink,
 * 1.5px at any size. Where its block has an ambience, the glyph is also the key that shows it again (a
 * tap plays it from the start); a tap on it is never the cell's drill-in. A name that is not Lucide's
 * draws nothing.
 */
@Component({
  selector: 'app-glyph',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NgTemplateOutlet, LucideDynamicIcon],
  template: `
    @if (icon(); as data) {
      @if (again(); as words) {
        <button type="button" class="again" [attr.aria-label]="words" (click)="replay($event)">
          <ng-container [ngTemplateOutlet]="drawing" />
        </button>
      } @else {
        <span class="still" role="img" [attr.aria-label]="label()">
          <ng-container [ngTemplateOutlet]="drawing" />
        </span>
      }
      <ng-template #drawing>
        <svg [lucideIcon]="data" [size]="size()" [strokeWidth]="1.5" [absoluteStrokeWidth]="true" aria-hidden="true"></svg>
      </ng-template>
    }
  `,
  styleUrl: './glyph.scss',
  host: {
    '[style.width.px]': 'box()',
    '[style.height.px]': 'box()',
  },
})
export class GlyphView {
  /** The glyph's name, as the model carries it. */
  readonly name = input<string | undefined>(undefined);
  /** Its side in px: 24 to 48 reads well. */
  readonly size = input(32);

  /** The glyph's side while it has a name, whether its icon has arrived or not: a new icon never moves
      the figure beside it. Without a name it takes no room. */
  protected readonly box = computed(() => (this.name() ? this.size() : 0));
  protected readonly icon = computed(() => glyphIcon(this.name())());
  protected readonly label = computed(() => glyphLabel(this.name() ?? ''));
  private readonly ambience = inject(BlockAmbience, { optional: true });
  /** What the key says, when there is an ambience to show again. */
  protected readonly again = computed(() => {
    const a = ambienceOf(this.ambience?.present());
    return a && this.icon() ? `${this.label()}: show the ${a.label} again` : '';
  });

  protected replay(e: Event): void {
    e.stopPropagation();
    this.ambience?.replay();
  }
}
