import type { Ambient } from '../../core/protocol/nocturn-protocol';

/** One cycle of an ambience: its layers end where they began, so it loops for as long as it is on
    screen without a seam (a-spec "Front panel"). */
export const PLAY_MS = 4800;

/**
 * One layer of an ambience: marks repeated on a tile, drawn in ink, and how a play moves them. A layer
 * moves by whole tiles (`move`), so the frame it ends on is the frame it started from: the still frame
 * is the texture itself, and reads as rain or snow whether it ever moved or not.
 */
export interface AmbientLayer {
  /** The tile the marks repeat on, in px. */
  tile: readonly [number, number];
  /** The marks in one tile, as SVG path data, stroked. */
  marks: string;
  /** The marks' stroke in px; with `butt` ends a mark `h1.5` long is a square (a snowflake). */
  width: number;
  ends?: 'round' | 'butt';
  /** How far one period moves the texture, in px: a whole number of tiles each way. */
  move: readonly [number, number];
  /** How long one period takes, in ms; a cycle holds as many as fit in PLAY_MS. */
  period: number;
  /** `ease`: one slow period that starts and stops softly (fog); `linear` otherwise. */
  easing?: 'linear' | 'ease';
  /** Its share of the ambience's ink, 0 to 1: a far layer is fainter. */
  ink: number;
}

/** A sun's rays in the cell's top end corner, centred on the corner itself. */
export interface AmbientRays {
  /** How many rays round the whole circle (a quarter of them show), long and short by turns. */
  count: number;
  /** Where a ray starts and where a long and a short one end, in px from the corner. */
  inner: number;
  long: number;
  short: number;
  /** The disc's edge, in px from the corner. */
  disc: number;
}

/** An ambience as the app draws it: its layers, and what else a play brings. */
export interface AmbienceKind {
  /** What it is called where a person is told of it (the glyph's key says "Show the rain again"). */
  label: string;
  layers: readonly AmbientLayer[];
  /** Two strikes of light in a play (a storm's lightning), faint, never three in a second. */
  flash?: boolean;
  /** A sun's rays, turned by two of them in a play and breathing. */
  rays?: AmbientRays;
}

/**
 * Every ambience a glance may carry behind it (`Decor.ambient`), by the name the daemon's set gives it
 * (internal/widget/decor.go): the type makes a name the daemon has and this table lacks a build error.
 * A new ambience is a constant there and an entry here, drawn by `app-ambient` from the data alone.
 */
export const AMBIENCES: Readonly<Record<Ambient, AmbienceKind>> = {
  rain: {
    label: 'rain',
    layers: [
      { tile: [16, 32], marks: 'M10 4l-1.5 6', width: 1, move: [-16, 64], period: 400, ink: 0.5 },
      { tile: [28, 56], marks: 'M18 6l-2.5 10M6 34l-2.5 10', width: 1.25, move: [-28, 112], period: 400, ink: 1 },
    ],
  },
  drizzle: {
    label: 'drizzle',
    layers: [
      { tile: [18, 36], marks: 'M6 6v2.5M14 24v2.5', width: 1, move: [0, 36], period: 1200, ink: 0.55 },
      { tile: [26, 52], marks: 'M8 8v3.5M20 34v3.5', width: 1, move: [0, 52], period: 800, ink: 0.9 },
    ],
  },
  snow: {
    label: 'snow',
    layers: [
      {
        tile: [24, 24],
        marks: 'M5 6h1.25M16 17h1.25',
        width: 1.25,
        ends: 'butt',
        move: [0, 24],
        period: 1600,
        ink: 0.55,
      },
      {
        tile: [40, 40],
        marks: 'M7 9h2M26 20h2M15 33h2',
        width: 2,
        ends: 'butt',
        move: [0, 40],
        period: 1200,
        ink: 1,
      },
    ],
  },
  storm: {
    label: 'storm',
    layers: [
      { tile: [16, 32], marks: 'M11 3l-3 6M4 19l-3 6', width: 1, move: [-16, 32], period: 300, ink: 0.55 },
      { tile: [26, 52], marks: 'M18 4l-5 10M9 30l-5 10', width: 1.5, move: [-26, 52], period: 240, ink: 1 },
    ],
    flash: true,
  },
  sun: {
    label: 'sun',
    layers: [],
    rays: { count: 24, inner: 30, long: 78, short: 54, disc: 18 },
  },
  fog: {
    label: 'fog',
    layers: [
      {
        tile: [90, 18],
        marks: 'M10 5h40M62 13h22',
        width: 1.5,
        move: [-90, 0],
        period: PLAY_MS,
        easing: 'ease',
        ink: 0.5,
      },
      {
        tile: [120, 26],
        marks: 'M4 7h52M70 19h40',
        width: 2.5,
        move: [120, 0],
        period: PLAY_MS,
        easing: 'ease',
        ink: 0.8,
      },
    ],
  },
};

/** The ambience a model names, or null for none and for a name this app does not know. */
export function ambienceOf(name: unknown): AmbienceKind | null {
  return typeof name === 'string' && Object.hasOwn(AMBIENCES, name) ? AMBIENCES[name as Ambient] : null;
}

/** A tile's marks as a mask: an SVG of them, stroked, as a CSS image. Only its alpha counts; the ink
    is the layer's background, a token. */
export function tileMask(l: AmbientLayer): string {
  const [w, h] = l.tile;
  const svg =
    `<svg xmlns="http://www.w3.org/2000/svg" width="${w}" height="${h}" viewBox="0 0 ${w} ${h}">` +
    `<path d="${l.marks}" fill="none" stroke="#000" stroke-width="${l.width}" stroke-linecap="${l.ends ?? 'round'}"/>` +
    `</svg>`;
  return `url("data:image/svg+xml,${encodeURIComponent(svg)}")`;
}

/** A sun's rays and disc edge as a mask, `2 * long` square, the corner at its centre. */
export function raysMask(r: AmbientRays): string {
  const c = r.long;
  const lines: string[] = [];
  for (let i = 0; i < r.count; i++) {
    const a = (i / r.count) * 2 * Math.PI;
    const end = i % 2 === 0 ? r.long : r.short;
    const p = (d: number): string => `${(c + Math.cos(a) * d).toFixed(2)} ${(c + Math.sin(a) * d).toFixed(2)}`;
    lines.push(`M${p(r.inner)}L${p(end)}`);
  }
  const svg =
    `<svg xmlns="http://www.w3.org/2000/svg" width="${2 * c}" height="${2 * c}" viewBox="0 0 ${2 * c} ${2 * c}">` +
    `<path d="${lines.join('')}" fill="none" stroke="#000" stroke-width="1" stroke-linecap="round"/>` +
    `<circle cx="${c}" cy="${c}" r="${r.disc}" fill="none" stroke="#000" stroke-width="1"/>` +
    `</svg>`;
  return `url("data:image/svg+xml,${encodeURIComponent(svg)}")`;
}

/** How many periods of a layer one cycle holds: as many as fit in PLAY_MS, at least one. */
export function periodsOf(l: AmbientLayer): number {
  return Math.max(1, Math.floor(PLAY_MS / l.period));
}
