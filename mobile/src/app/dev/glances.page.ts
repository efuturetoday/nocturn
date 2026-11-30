import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { IonContent } from '@ionic/angular/standalone';
import { APPEARANCES, ThemeService, type Appearance } from '../core/theme/theme.service';
import type { Ambient, Block, Glyph, StatModel } from '../core/protocol/nocturn-protocol';
import { AMBIENCES } from '../shared/blocks/ambiences';
import { BlockComponent } from '../shared/blocks/block';
import { GlyphView } from '../shared/blocks/glyph';
import { NPageBody, NPageHeader, NSectionHead, NSelect, type Choice } from '../shared/ui';

/** The glyphs the templates in the catalog name, and a few beside them. */
const GLYPHS: Glyph[] = [
  'sun',
  'moon',
  'cloud-sun',
  'cloud-moon',
  'cloud',
  'cloud-fog',
  'cloud-drizzle',
  'cloud-rain',
  'snowflake',
  'cloud-lightning',
  'train-front',
  'fuel',
  'package',
  'triangle-alert',
];

/** The sky each ambience stands for on the sheet: its glyph, a figure and a caption. */
const SKIES: Readonly<Record<Ambient, { glyph: Glyph; temp: number; text: string }>> = {
  rain: { glyph: 'cloud-rain', temp: 7, text: 'Light rain' },
  drizzle: { glyph: 'cloud-drizzle', temp: 9, text: 'Drizzle' },
  snow: { glyph: 'snowflake', temp: -2, text: 'Snow' },
  storm: { glyph: 'cloud-lightning', temp: 18, text: 'Thunderstorm' },
  sun: { glyph: 'sun', temp: 24, text: 'Clear sky' },
  fog: { glyph: 'cloud-fog', temp: 4, text: 'Fog' },
};

/**
 * Some glyphs (any of Lucide's may be named; they load as they are shown) at the sizes a glance draws it, and every ambience (`AMBIENCES`) behind a stat
 * cell as Home draws one, with the appearance switch: the sets on one sheet, to check them in both
 * themes. Development builds only (dev-routes.ts).
 */
@Component({
  selector: 'app-glances',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [IonContent, NPageHeader, NPageBody, NSectionHead, NSelect, GlyphView, BlockComponent],
  template: `
    <n-page-header heading="Glances" sub="dev · glyphs and ambiences" back="/app/chat" />
    <ion-content>
      <n-page-body>
        <n-section-head label="Appearance" />
        <n-select
          [options]="appearances"
          [value]="theme.appearance()"
          (valueChange)="setAppearance($event)"
          label="Appearance"
        />
        <n-section-head label="Glyphs" [count]="glyphs.length + ' · 24 32 48'" />
        <div class="sheet">
          @for (g of glyphs; track g) {
            <div class="glyph">
              <span class="sizes">
                <app-glyph [name]="g" [size]="24" />
                <app-glyph [name]="g" [size]="32" />
                <app-glyph [name]="g" [size]="48" />
              </span>
              <span class="name">{{ g }}</span>
            </div>
          }
        </div>
        <n-section-head label="Ambiences" [count]="cells.length + ' · tap a glyph'" />
        <div class="cells">
          @for (c of cells; track c.ambient) {
            <app-block chrome="compact" size="small" [block]="c.block" [attr.data-sky]="c.ambient" />
          }
        </div>
      </n-page-body>
    </ion-content>
  `,
  styleUrl: './glances.page.scss',
})
export class GlancesPage {
  protected readonly theme = inject(ThemeService);
  protected readonly appearances: Choice[] = APPEARANCES.map((a) => ({ value: a, label: a }));
  protected readonly glyphs: Glyph[] = GLYPHS;
  protected readonly cells = (Object.keys(AMBIENCES) as Ambient[]).map((ambient) => {
    const s = SKIES[ambient];
    const model: StatModel = { value: s.temp, unit: '°C', caption: s.text, glyph: s.glyph, ambient };
    const block: Block = { kind: 'stat', title: AMBIENCES[ambient].label, body: JSON.stringify(model) };
    return { ambient, block };
  });

  protected setAppearance(value: string | null): void {
    if (value) void this.theme.set(value as Appearance);
  }
}
