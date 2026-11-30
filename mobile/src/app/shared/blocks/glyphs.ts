import {
  LucideCloud,
  LucideCloudDrizzle,
  LucideCloudFog,
  LucideCloudLightning,
  LucideCloudMoon,
  LucideCloudRain,
  LucideCloudSnow,
  LucideCloudSun,
  LucideFuel,
  LucideMoon,
  LucidePackage,
  LucideSun,
  LucideTrainFront,
  LucideTriangleAlert,
  type LucideIconData,
} from '@lucide/angular';
import type { Glyph } from '../../core/protocol/nocturn-protocol';

/** A glyph as the app draws it. */
export interface GlyphKind {
  /** What a screen reader hears it called. */
  label: string;
  /** The line drawing: one of Lucide's (the drawer's family), stroked in ink at 1.5px whatever its
      size. */
  icon: LucideIconData;
  /** An 8px-at-48 square in the drawing's top end corner, in a signal colour, where the glyph means
      "look": the one colour a glyph may carry (a-spec, principle 4). */
  led?: 'ask';
}

/**
 * Every glyph a glance may carry beside its figure (`Decor.glyph`), by the name the daemon's set gives
 * it (internal/widget/decor.go): the type makes a name the daemon has and this table lacks, or the
 * other way round, a build error. A new glyph is a constant there and a line here.
 */
export const GLYPHS: Readonly<Record<Glyph, GlyphKind>> = {
  clear: { label: 'Clear', icon: LucideSun.icon },
  'clear-night': { label: 'Clear night', icon: LucideMoon.icon },
  'partly-cloudy': { label: 'Partly cloudy', icon: LucideCloudSun.icon },
  'partly-cloudy-night': { label: 'Partly cloudy night', icon: LucideCloudMoon.icon },
  cloudy: { label: 'Cloudy', icon: LucideCloud.icon },
  fog: { label: 'Fog', icon: LucideCloudFog.icon },
  drizzle: { label: 'Drizzle', icon: LucideCloudDrizzle.icon },
  rain: { label: 'Rain', icon: LucideCloudRain.icon },
  snow: { label: 'Snow', icon: LucideCloudSnow.icon },
  thunderstorm: { label: 'Thunderstorm', icon: LucideCloudLightning.icon, led: 'ask' },
  train: { label: 'Train', icon: LucideTrainFront.icon },
  fuel: { label: 'Fuel', icon: LucideFuel.icon },
  parcel: { label: 'Parcel', icon: LucidePackage.icon },
  alert: { label: 'Alert', icon: LucideTriangleAlert.icon, led: 'ask' },
};

/** The glyph a model names, or null for none and for a name this app does not know (a newer daemon). */
export function glyphOf(name: unknown): GlyphKind | null {
  return typeof name === 'string' && Object.hasOwn(GLYPHS, name) ? GLYPHS[name as Glyph] : null;
}
