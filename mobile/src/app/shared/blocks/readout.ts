/**
 * The chart's readout (ADR-33): what a pointer, a finger or a key on a chart reads, and what the
 * readout says. Pure, so it is tested without Vega or a screen: `chart.ts` hands it Vega's scenegraph
 * and scales, `chart-view.ts` draws what it returns.
 *
 * Most charts are read along an axis (`readAxis`): a rule at the data's x nearest to the pointer, and
 * the value of every series there, one line each in its colour (`columns`, `columnAt`,
 * `readColumn`). Bars of categories laid along y (a horizontal bar chart) are read along y. Where
 * "the nearest x" means nothing (a pie, a heatmap, views side by side) the readout is the nearest
 * mark's own tooltip fields (`nearestPoint`, `readoutOf`). What is read is what Vega drew: the
 * scenegraph's items, each carrying the tooltip Vega-Lite made from its encoded fields (or the spec's
 * own), never the DOM.
 *
 * A finger is wide and covers what it touches, and a line is one path over many points, so a mark is
 * found by its nearest point within reach, a bar or a slice by being inside it.
 */

/** The part of a Vega scenegraph item the readout reads. */
export interface SceneItem {
  x?: number;
  y?: number;
  width?: number;
  height?: number;
  x2?: number;
  y2?: number;
  startAngle?: number;
  endAngle?: number;
  innerRadius?: number;
  outerRadius?: number;
  fill?: unknown;
  stroke?: unknown;
  tooltip?: unknown;
  items?: SceneMark[];
}

/** A mark of the scenegraph: its type and its items. */
export interface SceneMark {
  marktype: string;
  items?: SceneItem[];
}

/** An item that carries a tooltip, with the offset of the groups it stands in. */
export interface ScenePoint {
  marktype: string;
  item: SceneItem;
  ox: number;
  oy: number;
}

/** The mark a tap meant: its tooltip value and the point the readout points at, in the scene's
    coordinates. */
export interface Hit {
  value: unknown;
  x: number;
  y: number;
}

/** How far from a mark a tap still means it, in pixels: about a fingertip. */
export const REACH = 28;

/** Text is a label of a mark, not a mark: it is never read. */
const UNREAD = new Set(['text', 'group']);

/** Every item of the scene with a tooltip, in the order Vega draws them. */
export function scenePoints(root: SceneMark): ScenePoint[] {
  const out: ScenePoint[] = [];
  const visit = (mark: SceneMark, ox: number, oy: number): void => {
    for (const item of mark.items ?? []) {
      if (mark.marktype === 'group') {
        for (const child of item.items ?? []) visit(child, ox + (item.x ?? 0), oy + (item.y ?? 0));
        continue;
      }
      if (UNREAD.has(mark.marktype) || item.tooltip == null || item.tooltip === '') continue;
      out.push({ marktype: mark.marktype, item, ox, oy });
    }
  };
  visit(root, 0, 0);
  return out;
}

/** The index of the point nearest to (px, py) within `reach`; a bar or a slice the point is inside
    wins outright. -1 when nothing is near. */
export function nearestPoint(points: readonly ScenePoint[], px: number, py: number, reach = REACH): number {
  let best = -1;
  let bestDistance = reach;
  points.forEach((p, i) => {
    const near = distanceTo(p.marktype, p.item, px - p.ox, py - p.oy);
    if (near !== null && near <= bestDistance) {
      bestDistance = near;
      best = i;
    }
  });
  return best;
}

/** The item with a tooltip nearest to (px, py), within `reach`. Null when nothing is near. */
export function nearestMark(root: SceneMark, px: number, py: number, reach = REACH): Hit | null {
  const points = scenePoints(root);
  const i = nearestPoint(points, px, py, reach);
  if (i < 0) return null;
  return { value: points[i].item.tooltip, ...markPoint(points[i]) };
}

/** The point on a mark its readout points at: the middle of a bar's top, of a slice, a point. */
export function markPoint(p: ScenePoint): { x: number; y: number } {
  const it = p.item;
  const x = it.x ?? 0;
  const y = it.y ?? 0;
  if (p.marktype === 'rect') {
    const w = it.width ?? 0;
    return { x: p.ox + x + w / 2, y: p.oy + Math.min(y, y + (it.height ?? 0)) };
  }
  if (p.marktype === 'arc') {
    const mid = ((it.startAngle ?? 0) + (it.endAngle ?? 0)) / 2;
    const at = ((it.innerRadius ?? 0) + (it.outerRadius ?? 0)) / 2;
    return { x: p.ox + x + Math.sin(mid) * at, y: p.oy + y - Math.cos(mid) * at };
  }
  return { x: p.ox + x, y: p.oy + y };
}

/** How far (px, py) is from an item, in its group's coordinates; null for a slice it is not inside. */
function distanceTo(marktype: string, item: SceneItem, px: number, py: number): number | null {
  const x = item.x ?? 0;
  const y = item.y ?? 0;
  if (marktype === 'rect') {
    const x1 = Math.min(x, x + (item.width ?? 0));
    const x2 = Math.max(x, x + (item.width ?? 0));
    const y1 = Math.min(y, y + (item.height ?? 0));
    const y2 = Math.max(y, y + (item.height ?? 0));
    const dx = px < x1 ? x1 - px : px > x2 ? px - x2 : 0;
    const dy = py < y1 ? y1 - py : py > y2 ? py - y2 : 0;
    return Math.hypot(dx, dy);
  }
  if (marktype === 'arc') {
    // Vega's angles start at twelve o'clock and run clockwise.
    const dx = px - x;
    const dy = py - y;
    const r = Math.hypot(dx, dy);
    const turn = 2 * Math.PI;
    const angle = (Math.atan2(dx, -dy) + turn) % turn;
    // Vega-Lite may draw a slice from its end angle back to its start.
    const a = item.startAngle ?? 0;
    const b = item.endAngle ?? turn;
    const inside =
      r >= (item.innerRadius ?? 0) &&
      r <= (item.outerRadius ?? 0) &&
      angle >= Math.min(a, b) &&
      angle <= Math.max(a, b);
    return inside ? 0 : null;
  }
  return Math.hypot(px - x, py - y);
}

// ── along an axis ───────────────────────────────────────────────────────────

export type Axis = 'x' | 'y';

/** The part of a Vega scale the readout uses. */
export interface ScaleLike {
  (value: unknown): number;
  type?: string;
  domain(): unknown[];
  bandwidth?(): number;
  invert?(px: number): unknown;
}

const DISCRETE = new Set(['band', 'point', 'ordinal']);
const TEMPORAL = new Set(['time', 'utc']);
export const isDiscrete = (s: ScaleLike | null | undefined): boolean => !!s && DISCRETE.has(s.type ?? '');

/** Whether a scale is of time: a column's label is then made from it, not from the tooltip, whose
    default date leaves the hour out. */
export const isTemporal = (s: ScaleLike | null): boolean => !!s && TEMPORAL.has(s.type ?? '');

/** Marks read by the mark itself, not along an axis: slices, cells of a heatmap, shapes, labels. */
const BY_MARK = new Set(['arc', 'rect', 'geoshape', 'image', 'text']);
/** Marks whose items stand at the data's x (or y) values. */
const ALONG = new Set(['line', 'area', 'symbol', 'rect', 'trail']);
/** Keys that put views side by side or under each other, each with axes of its own. */
const COMPOSED = ['concat', 'hconcat', 'vconcat', 'facet', 'repeat'];

type Json = Record<string, unknown>;
const isObject = (v: unknown): v is Json => !!v && typeof v === 'object' && !Array.isArray(v);

/** The spec and every layer under it, the spec first. */
function units(spec: Json): Json[] {
  const layers = Array.isArray(spec['layer']) ? spec['layer'].filter(isObject) : [];
  return [spec, ...layers.flatMap(units)];
}

/** The mark types a spec draws, as Vega-Lite names them. */
function markTypes(spec: Json): string[] {
  return units(spec).flatMap((u) => {
    const m = u['mark'];
    if (typeof m === 'string') return [m];
    if (isObject(m) && typeof m['type'] === 'string') return [m['type']];
    return [];
  });
}

/**
 * The axis a chart is read along, or null when it is read by its marks: views side by side (or
 * faceted), a pie, a heatmap (both axes of categories, or `rect` marks), anything drawn only in
 * marks that stand on no axis. Bars of categories along y are read along y; everything else that has
 * an x along x.
 */
export function readAxis(spec: Json, x: ScaleLike | null, y: ScaleLike | null): Axis | null {
  if (COMPOSED.some((k) => k in spec)) return null;
  const faceted = (u: Json): boolean =>
    isObject(u['encoding']) && ['row', 'column', 'facet'].some((c) => c in (u['encoding'] as Json));
  if (units(spec).some(faceted)) return null;
  const marks = markTypes(spec);
  if (marks.includes('arc') || (marks.length && marks.every((m) => BY_MARK.has(m)))) return null;
  if (isDiscrete(x) && isDiscrete(y)) return null;
  if (x && !isDiscrete(x) && isDiscrete(y)) return 'y';
  return x ? 'x' : null;
}

/** Whether a point stands at the data's x (or y): a line's, an area's, a point's, a bar's. */
export const standsAlong = (p: ScenePoint): boolean => ALONG.has(p.marktype);

/** Where a point stands along the axis: a point's own place, a bar's middle. */
export function along(p: ScenePoint, axis: Axis): number {
  const it = p.item;
  if (p.marktype === 'rect')
    return axis === 'x' ? p.ox + (it.x ?? 0) + (it.width ?? 0) / 2 : p.oy + (it.y ?? 0) + (it.height ?? 0) / 2;
  return axis === 'x' ? p.ox + (it.x ?? 0) : p.oy + (it.y ?? 0);
}

/** The point on a mark the rule marks: a line's point, the end of a bar. */
export function tipOf(p: ScenePoint, axis: Axis): { x: number; y: number } {
  const it = p.item;
  if (p.marktype === 'rect' && axis === 'y') {
    const x = it.x ?? 0;
    return { x: p.ox + Math.max(x, x + (it.width ?? 0)), y: p.oy + (it.y ?? 0) + (it.height ?? 0) / 2 };
  }
  return markPoint(p);
}

/**
 * What snaps a place along the axis to the column it belongs to: for categories the middle of the
 * band it lies in (bars grouped side by side are one column), else the place itself to half a pixel
 * (points drawn at one x are one column).
 */
export function snapper(scale: ScaleLike | null): (at: number) => number {
  if (scale && isDiscrete(scale)) {
    const bw = scale.bandwidth?.() ?? 0;
    const centres = scale
      .domain()
      .map((d) => scale(d) + bw / 2)
      .filter(Number.isFinite);
    if (centres.length)
      return (at) => {
        let best = centres[0];
        for (const c of centres) if (Math.abs(c - at) < Math.abs(best - at)) best = c;
        return best;
      };
  }
  return (at) => Math.round(at * 2) / 2;
}

/** The columns along the axis inside [from, to], in order: where the rule can stand. */
export function columns(
  points: readonly ScenePoint[],
  axis: Axis,
  snap: (at: number) => number,
  [from, to]: readonly [number, number],
): number[] {
  const at = new Set<number>();
  for (const p of points) {
    if (!ALONG.has(p.marktype)) continue;
    const c = snap(along(p, axis));
    if (c >= from - 0.5 && c <= to + 0.5) at.add(c);
  }
  return [...at].sort((a, b) => a - b);
}

/** The column nearest to `at`, or null when the chart has none. */
export function nearestColumn(cols: readonly number[], at: number): number | null {
  let best: number | null = null;
  for (const c of cols) if (best === null || Math.abs(c - at) < Math.abs(best - at)) best = c;
  return best;
}

/** The points of the column at `at`. */
export function columnAt(
  points: readonly ScenePoint[],
  axis: Axis,
  snap: (at: number) => number,
  at: number,
): ScenePoint[] {
  return points.filter((p) => ALONG.has(p.marktype) && Math.abs(snap(along(p, axis)) - at) < 0.5);
}

/** Which tooltip keys name the axis's field and which a series' (its colour, shape, detail). */
export interface ChannelKeys {
  axis(key: string): boolean;
  series(key: string): boolean;
}

const SERIES = ['color', 'fill', 'stroke', 'shape', 'detail', 'strokeDash'];
const escape = (s: string): string => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');

/**
 * The tooltip keys a spec's channels give their fields: a field's title, else its name, which
 * Vega-Lite's own titles contain ("Sum of mm", "time (hours)"), and the title the spec's own
 * tooltip gives the same field. A series by the axis's own field is no series.
 */
export function channelKeys(spec: Json, axis: Axis): ChannelKeys {
  const encodings = units(spec)
    .map((u) => u['encoding'])
    .filter(isObject);
  const defs = (channels: string[]): Json[] =>
    encodings.flatMap((e) => channels.flatMap((c) => [e[c]].flat().filter(isObject)));
  const tooltips = defs(['tooltip']);
  const fieldOf = (d: Json): string | null => (typeof d['field'] === 'string' ? d['field'] : null);
  const axisFields = new Set(defs([axis]).flatMap((d) => fieldOf(d) ?? []));
  const matcher = (channels: string[], except: Set<string>): ((key: string) => boolean) => {
    const titles = new Set<string>();
    const words: RegExp[] = [];
    for (const d of defs(channels)) {
      const field = fieldOf(d);
      if (field && except.has(field)) continue;
      if (typeof d['title'] === 'string') titles.add(d['title']);
      if (!field) continue;
      titles.add(field);
      words.push(new RegExp(`(^|[^\\w])${escape(field)}([^\\w]|$)`, 'i'));
      for (const t of tooltips) if (t['field'] === field && typeof t['title'] === 'string') titles.add(t['title']);
    }
    return (key) => titles.has(key) || words.some((w) => w.test(key));
  };
  return { axis: matcher([axis], new Set()), series: matcher([...SERIES, `${axis}Offset`], axisFields) };
}

/** One line of the readout: a label in capitals, a value in Mono, a series' colour. */
export interface ReadoutRow {
  key: string;
  value: string;
  colour?: string | null;
}

export interface Readout {
  /** A heading: the column's x, or a tooltip's `title` field. */
  title: string;
  rows: ReadoutRow[];
  /** Lines left out, past what the readout shows. */
  more?: number;
}

/** The most lines a readout shows, in full and in a panel's cell. */
export const MAX_ROWS = 8;
export const MAX_ROWS_COMPACT = 4;

/**
 * The readout of a column: its x as the heading (`label`, else the tooltip's own x field), then a
 * line per series, named by its series field (else by the value's own title) in the series' colour.
 * A line and the points drawn on it say the same and are one line.
 */
export function readColumn(
  points: readonly ScenePoint[],
  keys: ChannelKeys,
  label: string | null,
  compact = false,
): Readout {
  let title = label ?? '';
  const rows: ReadoutRow[] = [];
  const seen = new Set<string>();
  for (const p of points) {
    const colour = colourOf(p);
    const tip = p.item.tooltip;
    const entries: [string, unknown][] = isObject(tip) && !(tip instanceof Date) ? Object.entries(tip) : [['', tip]];
    let series = '';
    const rest: [string, unknown][] = [];
    for (const [k, v] of entries) {
      if (k && keys.axis(k)) {
        if (!title) title = valueText(v, compact);
      } else if (k && !series && keys.series(k)) series = valueText(v, compact);
      else if (k !== 'title') rest.push([k, v]);
    }
    for (const [k, v] of rest) {
      const key = series ? (rest.length > 1 ? `${series} ${k}` : series) : k;
      const row = { key, value: valueText(v, compact), colour };
      const id = `${row.key}\u0000${row.value}`;
      if (seen.has(id)) continue;
      seen.add(id);
      rows.push(row);
    }
  }
  return cut({ title, rows }, compact);
}

/** A tooltip value, as Vega-Lite makes it (an object of field titles to values, or one value), as
    the readout's lines; the first in the mark's colour when it has one. */
export function readoutOf(value: unknown, compact = false, colour: string | null = null): Readout {
  if (isObject(value) && !(value instanceof Date)) {
    let title = '';
    const rows: ReadoutRow[] = [];
    for (const [key, v] of Object.entries(value)) {
      if (key === 'title') title = valueText(v, compact);
      else rows.push({ key, value: valueText(v, compact) });
    }
    if (colour && rows[0]) rows[0].colour = colour;
    return cut({ title, rows }, compact);
  }
  return { title: '', rows: [{ key: '', value: valueText(value, compact), ...(colour ? { colour } : {}) }] };
}

function cut(r: Readout, compact: boolean): Readout {
  const max = compact ? MAX_ROWS_COMPACT : MAX_ROWS;
  if (r.rows.length <= max) return r;
  return { ...r, rows: r.rows.slice(0, max - 1), more: r.rows.length - (max - 1) };
}

/** What the readout says as one line, for a screen reader. */
export function readoutText(r: Readout): string {
  const rows = r.rows.map((row) => [row.key, row.value].filter(Boolean).join(' ')).join(', ');
  const more = r.more ? `, ${r.more} more` : '';
  return [r.title, rows + more].filter(Boolean).join(': ');
}

/** A series' colour as the mark is drawn: a line's stroke, else its fill. Only a plain colour is
    taken, so nothing a spec sets (`url(…)`) reaches a style. */
export function colourOf(p: ScenePoint): string | null {
  const { fill, stroke } = p.item;
  const lineish = p.marktype === 'line' || p.marktype === 'trail' || p.marktype === 'rule';
  return (lineish ? plainColour(stroke) : plainColour(fill)) ?? plainColour(lineish ? fill : stroke);
}

const PLAIN_COLOUR = /^(#[0-9a-f]{3,8}|(rgba?|hsla?)\([\d\s.,%+-]+\)|[a-z]+)$/i;
function plainColour(c: unknown): string | null {
  if (typeof c !== 'string') return null;
  const t = c.trim();
  return PLAIN_COLOUR.test(t) && !/^(transparent|none)$/i.test(t) ? t : null;
}

/** A value as the readout writes it: numbers without float noise (fewer decimals in a cell), a
    date as its day. */
export function valueText(v: unknown, compact = false): string {
  if (v == null) return '';
  if (typeof v === 'number') return numberText(v, compact);
  if (typeof v === 'string') return /^-?\d+(\.\d+)?(e[-+]?\d+)?$/i.test(v.trim()) ? numberText(+v, compact) : v;
  if (v instanceof Date) return v.toISOString().slice(0, 10);
  if (Array.isArray(v)) return v.map((c) => valueText(c, compact)).join(', ');
  if (typeof v === 'object') return JSON.stringify(v);
  return String(v);
}

/** A number in six significant digits; in a cell whole from 100, to one decimal from 1, else to two
    significant digits. */
export function numberText(n: number, compact = false): string {
  if (!Number.isFinite(n)) return String(n);
  if (!compact) return String(+n.toPrecision(6));
  const a = Math.abs(n);
  if (a >= 100) return String(Math.round(n));
  if (a >= 1) return String(Math.round(n * 10) / 10);
  return String(+n.toPrecision(2));
}

// ── the label of a column ───────────────────────────────────────────────────

const DAY = 86_400_000;
const WEEKDAYS = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];
const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
const two = (n: number): string => String(n).padStart(2, '0');

/** The smallest step between the times of the columns, in milliseconds (a day when there is none). */
export function timeStep(times: readonly number[]): number {
  const sorted = [...times].filter(Number.isFinite).sort((a, b) => a - b);
  let step = Infinity;
  for (let i = 1; i < sorted.length; i++) {
    const d = sorted[i] - sorted[i - 1];
    if (d > 0 && d < step) step = d;
  }
  return Number.isFinite(step) ? step : DAY;
}

/**
 * A time as fine as the data's steps: `14:00` within a day (in full with its day, `Mon 30 Nov
 * 14:00`), `Mon 30` for days (`Mon 30 Nov`), `Nov` for months (`Nov 2026`), the year for years.
 */
export function timeText(ms: number, step: number, compact = false, utc = false): string {
  const d = new Date(ms);
  const [year, month, date, weekday, hours, minutes, seconds] = utc
    ? [
        d.getUTCFullYear(),
        d.getUTCMonth(),
        d.getUTCDate(),
        d.getUTCDay(),
        d.getUTCHours(),
        d.getUTCMinutes(),
        d.getUTCSeconds(),
      ]
    : [d.getFullYear(), d.getMonth(), d.getDate(), d.getDay(), d.getHours(), d.getMinutes(), d.getSeconds()];
  const day = `${WEEKDAYS[weekday]} ${date}`;
  if (step < DAY) {
    const time = `${two(hours)}:${two(minutes)}${step < 60_000 ? `:${two(seconds)}` : ''}`;
    return compact ? time : `${day} ${MONTHS[month]} ${time}`;
  }
  if (step < 28 * DAY) return compact ? day : `${day} ${MONTHS[month]}`;
  if (step < 365 * DAY) return compact ? MONTHS[month] : `${MONTHS[month]} ${year}`;
  return String(year);
}

/**
 * The label of the column at `at` from the axis's scale: the category whose band it is, the time
 * (as fine as `step`), or the number there. Null when the scale says nothing.
 */
export function scaleLabel(scale: ScaleLike | null, at: number, step: number, compact = false): string | null {
  if (!scale) return null;
  if (isDiscrete(scale)) {
    const bw = scale.bandwidth?.() ?? 0;
    let best: unknown = null;
    let distance = Infinity;
    for (const d of scale.domain()) {
      const c = Math.abs(scale(d) + bw / 2 - at);
      if (c < distance) [best, distance] = [d, c];
    }
    return best == null ? null : valueText(best, compact);
  }
  const v = scale.invert?.(at);
  // To the second: a column's pixel turned back into a time lands a hair before it.
  if (isTemporal(scale) && (v instanceof Date || typeof v === 'number'))
    return timeText(Math.round(+v / 1000) * 1000, step, compact, scale.type === 'utc');
  return typeof v === 'number' ? numberText(v, compact) : null;
}

// ── where the readout goes ──────────────────────────────────────────────────

/** What the readout is placed by: its rule, the plot's data area, the marks it reads. */
export interface Placed {
  rule: { axis: Axis; at: number } | null;
  area: { left: number; top: number; width: number; height: number };
  marks: readonly { x: number; y: number }[];
}

/**
 * Where the readout's box goes, always inside the chart's `bounds`: beside a vertical rule at the
 * top of the plot, on its right, or on its left where the right has no room; under a horizontal rule
 * at the plot's right end, or over it near the bottom; beside a mark read by itself, at its height.
 */
export function placeReadout(
  at: Placed,
  box: { width: number; height: number },
  bounds: { width: number; height: number },
  gap = 8,
): { left: number; top: number; flipped: boolean } {
  const clampX = (x: number): number => Math.max(0, Math.min(x, bounds.width - box.width));
  const clampY = (y: number): number => Math.max(0, Math.min(y, bounds.height - box.height));
  const beside = (x: number): { left: number; flipped: boolean } =>
    x + gap + box.width <= bounds.width
      ? { left: x + gap, flipped: false }
      : { left: x - gap - box.width, flipped: true };
  if (at.rule?.axis === 'y') {
    const flipped = at.rule.at + gap + box.height > bounds.height;
    const top = flipped ? at.rule.at - gap - box.height : at.rule.at + gap;
    return { left: clampX(at.area.left + at.area.width - box.width), top: clampY(top), flipped };
  }
  if (at.rule) {
    const { left, flipped } = beside(at.rule.at);
    return { left: clampX(left), top: clampY(at.area.top), flipped };
  }
  const mark = at.marks[0] ?? { x: at.area.left, y: at.area.top };
  const { left, flipped } = beside(mark.x);
  return { left: clampX(left), top: clampY(mark.y - box.height / 2), flipped };
}
