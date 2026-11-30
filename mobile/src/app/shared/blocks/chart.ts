import type { ThemeColours } from '../tokens';
import { checkSpec } from './chart-spec';
import { inkRamp } from './ink';
import {
  REACH,
  along as alongAxis,
  isDiscrete,
  channelKeys,
  columnAt,
  columns,
  colourOf,
  isTemporal,
  markPoint,
  nearestColumn,
  nearestPoint,
  readAxis,
  readColumn,
  readoutOf,
  scaleLabel,
  scenePoints,
  snapper,
  standsAlong,
  timeStep,
  tipOf,
  type Axis,
  type Readout,
  type ScaleLike,
  type SceneItem,
  type SceneMark,
  type ScenePoint,
} from './readout';

/**
 * A chart block, drawn from its Vega-Lite spec by Vega in the app (ADR-33). The libraries are loaded
 * the first time a chart is drawn, never before (`import()`), so the start of the app does not pay
 * for them.
 *
 * The spec is model output. It is drawn so that it can reach nothing: its own config, background and
 * size are replaced by the app's, every load goes through a loader that refuses (no data, image or
 * script is fetched), any `url` or `href` is refused before Vega sees it, and so is a spec that would
 * make more rows, bins or ticks than a phone draws (`checkSpec`, chart-spec.ts); its expressions are
 * evaluated by Vega's interpreter, never compiled into functions.
 *
 * A pointer, a finger or a key reads the chart (`probe`, `step`; readout.ts): along its x, every
 * series' value at the data's x nearest to it, or, where an x means nothing (a pie, a heatmap), the
 * nearest mark's own fields. Every mark carries a tooltip for it, the spec's own or one made from its
 * encoded fields (`chartConfig`), read from Vega's scenegraph; Vega's own tooltip is switched off.
 * Full screen, a chart with a continuous axis also pans and zooms (`zoomable`).
 */
export interface DrawnChart {
  svg(): Promise<string>;
  png(): Promise<string>;
  /** How the chart is read: along x or y, by its nearest mark, or not at all (no mark has a value). */
  readonly reads: Axis | 'mark' | null;
  /** What a pointer at (clientX, clientY) reads: the nearest column, or the mark within reach. */
  probe(clientX: number, clientY: number): Probe | null;
  /** The column (or mark) a key steps to from `from`: the next or the one before, the first or the
      last; without `from`, the first going on and the last going back. */
  step(from: Probe | null, by: -1 | 1 | 'first' | 'last'): Probe | null;
  destroy(): void;
}

/** What a chart reads at a pointer or a key, in pixels from the top left of the element drawn into. */
export interface Probe {
  readout: Readout;
  /** The rule across the plot at the column: at an x (a vertical hairline), or at a y. None for a
      mark read by itself. */
  rule: { axis: Axis; at: number } | null;
  /** The plot's data area, which the rule spans and the readout stays near. */
  area: { left: number; top: number; width: number; height: number };
  /** The points read, each in its series' colour. */
  marks: { x: number; y: number; colour: string | null }[];
  /** Where it was read, for `step`: the column's place along the axis in the scene, or the mark's
      index. */
  at: number;
}

export interface ChartOptions {
  /** Drawn on the whole screen, where a continuous axis pans and zooms. */
  zoom?: boolean;
  /** Drawn in a panel's cell: the readout writes fewer decimals and a short x. */
  compact?: boolean;
}

/** The height of a single view inline, which a spec rarely sets well for a phone; full screen gives
    it half the screen. */
const HEIGHT = 200;

/** Draw `body` into `el`, `width` pixels wide. Throws with a reason a person can read. */
export async function drawChart(
  el: HTMLElement,
  body: string,
  theme: ThemeColours,
  width: number,
  height = HEIGHT,
  options: ChartOptions = {},
): Promise<DrawnChart> {
  const prepared = prepare(body, width, height);
  const spec = options.zoom ? (zoomable(prepared) ?? prepared) : prepared;
  const [vega, vegaLite, interpreter] = await Promise.all([
    import('vega'),
    import('vega-lite'),
    import('vega-interpreter'),
  ]);
  const compiled = vegaLite.compile(spec as never, { config: chartConfig(theme) as never }).spec;
  const runtime = vega.parse(compiled, undefined, { ast: true });
  const loader = vega.loader();
  const refuse = (): Promise<never> => Promise.reject(new Error('nothing is fetched'));
  loader.load = refuse;
  loader.sanitize = refuse;
  const view = new vega.View(runtime, {
    renderer: 'svg',
    container: el,
    hover: true,
    loader,
    expr: interpreter.expressionInterpreter,
    // The readout is the app's own; Vega's would set a title attribute on hover.
    tooltip: () => undefined,
  });
  await view.runAsync();
  const stopPinch = spec !== prepared ? pinchToWheel(el) : () => undefined;
  const reader = chartReader(
    () => (view.scenegraph() as unknown as { root: SceneMark }).root,
    (name) => {
      try {
        return (view.scale(name) as unknown as ScaleLike | undefined) ?? null;
      } catch {
        return null; // a composed view names its scales otherwise
      }
    },
    () => {
      const at = (el.querySelector('svg') ?? el).getBoundingClientRect();
      const box = el.getBoundingClientRect();
      // The scene is drawn at its origin inside the padding.
      const [x, y] = view.origin();
      const pad = view.padding() as { left?: number; top?: number };
      const ox = x + (pad.left ?? 0);
      const oy = y + (pad.top ?? 0);
      return { left: at.left - box.left + ox, top: at.top - box.top + oy, clientX: at.left + ox, clientY: at.top + oy };
    },
    prepared,
    !!options.compact,
  );
  return {
    svg: () => view.toSVG(),
    png: () => view.toImageURL('png', 2),
    ...reader,
    destroy: () => {
      stopPinch();
      view.finalize();
    },
  };
}

/** Where the scene's origin is: from the element's top left, and on the screen. */
export interface SceneOrigin {
  left: number;
  top: number;
  clientX: number;
  clientY: number;
}

/**
 * What reads a drawn chart: its readout at a pointer or a key, from the scene `root` gives (anew on
 * each read: a pan or a zoom moves its items), the view's scales and where its origin is. Exported
 * for the tests, which hand it a scene of their own.
 */
export function chartReader(
  root: () => SceneMark,
  scale: (name: string) => ScaleLike | null,
  origin: () => SceneOrigin,
  spec: Record<string, unknown>,
  compact: boolean,
): Pick<DrawnChart, 'reads' | 'probe' | 'step'> {
  const axis = readAxis(spec, scale('x'), scale('y'));
  const reads = !scenePoints(root()).length ? null : (axis ?? 'mark');
  const keys = axis ? channelKeys(spec, axis) : null;
  let step: number | null = null;

  const area = (o: SceneOrigin): Probe['area'] => {
    const unit = (root().items?.[0] ?? {}) as SceneItem;
    return { left: o.left, top: o.top, width: unit.width ?? 0, height: unit.height ?? 0 };
  };

  /** The columns of the scene along the axis, inside its data area. */
  const along = (a: Axis): { points: ScenePoint[]; snap: (at: number) => number; cols: number[]; o: SceneOrigin } => {
    const o = origin();
    const points = scenePoints(root());
    const snap = snapper(scale(a));
    const { width, height } = area(o);
    return { points, snap, cols: columns(points, a, snap, [0, a === 'x' ? width : height]), o };
  };

  const columnProbe = (
    a: Axis,
    points: ScenePoint[],
    snap: (at: number) => number,
    at: number,
    o: SceneOrigin,
  ): Probe => {
    const s = scale(a);
    const read = columnAt(points, a, snap, at);
    // The column's own place, not the half pixel it snapped to: the time there is the data's.
    const exact = isDiscrete(s) || !read.length ? at : alongAxis(read[0], a);
    if (isTemporal(s) && step === null)
      step = timeStep(
        points.filter(standsAlong).map((p) => Math.round(Number(s!.invert?.(alongAxis(p, a))) / 1000) * 1000),
      );
    const readout = readColumn(read, keys!, isTemporal(s) ? scaleLabel(s, exact, step!, compact) : null, compact);
    if (!readout.title) readout.title = scaleLabel(s, exact, step ?? 0, compact) ?? '';
    const seen = new Set<string>();
    const marks: Probe['marks'] = [];
    const box = area(o);
    for (const p of read) {
      const t = tipOf(p, a);
      // A point zoomed out of view is read, not marked.
      if (t.x < -1 || t.y < -1 || t.x > box.width + 1 || t.y > box.height + 1) continue;
      const id = `${Math.round(t.x)},${Math.round(t.y)}`;
      if (seen.has(id)) continue; // a line and the point drawn on it
      seen.add(id);
      marks.push({ x: t.x + o.left, y: t.y + o.top, colour: colourOf(p) });
    }
    return { readout, rule: { axis: a, at: exact + (a === 'x' ? o.left : o.top) }, area: box, marks, at };
  };

  const markProbe = (points: ScenePoint[], i: number, o: SceneOrigin): Probe => {
    const p = points[i];
    const at = markPoint(p);
    const colour = colourOf(p);
    return {
      readout: readoutOf(p.item.tooltip, compact, colour),
      rule: null,
      area: area(o),
      marks: [{ x: at.x + o.left, y: at.y + o.top, colour }],
      at: i,
    };
  };

  const index = (n: number, from: number | null, by: -1 | 1 | 'first' | 'last'): number => {
    if (by === 'first') return 0;
    if (by === 'last') return n - 1;
    if (from === null) return by > 0 ? 0 : n - 1;
    return Math.max(0, Math.min(n - 1, from + by));
  };

  return {
    reads,
    probe: (clientX, clientY) => {
      if (!reads) return null;
      if (axis) {
        const { points, snap, cols, o } = along(axis);
        const at = nearestColumn(cols, axis === 'x' ? clientX - o.clientX : clientY - o.clientY);
        return at === null ? null : columnProbe(axis, points, snap, at, o);
      }
      const o = origin();
      const points = scenePoints(root());
      const i = nearestPoint(points, clientX - o.clientX, clientY - o.clientY, REACH);
      return i < 0 ? null : markProbe(points, i, o);
    },
    step: (from, by) => {
      if (!reads) return null;
      if (axis) {
        const { points, snap, cols, o } = along(axis);
        if (!cols.length) return null;
        const near = from ? nearestColumn(cols, from.at) : null;
        return columnProbe(
          axis,
          points,
          snap,
          cols[index(cols.length, near === null ? null : cols.indexOf(near), by)],
          o,
        );
      }
      const o = origin();
      const points = scenePoints(root());
      if (!points.length) return null;
      return markProbe(points, index(points.length, from ? from.at : null, by), o);
    },
  };
}

/** The param that pans and zooms a view's continuous axes: a drag of one finger (or the mouse) pans,
    the wheel zooms, a double tap resets. A second finger is not a drag: it pinches (`pinchToWheel`). */
export const ZOOM_PARAM = 'n_zoom';

const CONTINUOUS = new Set(['quantitative', 'temporal']);

/**
 * The spec with its continuous axes bound to a pan and zoom, or null when it has none to bind: a
 * single view, or a layer (the param on its first layer), whose x or y is quantitative or temporal.
 * Composed views and charts of categories are left as they are.
 */
export function zoomable(spec: Record<string, unknown>): Record<string, unknown> | null {
  const layers = Array.isArray(spec['layer']) ? (spec['layer'] as Record<string, unknown>[]) : null;
  const unit = 'mark' in spec ? spec : layers?.[0];
  if (!unit || typeof unit !== 'object') return null;
  const encoding = { ...(spec['encoding'] as object), ...(unit['encoding'] as object) } as Record<
    string,
    { type?: string } | undefined
  >;
  const encodings = (['x', 'y'] as const).filter((c) => CONTINUOUS.has(encoding[c]?.type ?? ''));
  if (!encodings.length) return null;
  const param = {
    name: ZOOM_PARAM,
    select: {
      type: 'interval',
      encodings,
      translate: '[pointerdown[event.isPrimary], window:pointerup] > window:pointermove![event.isPrimary]',
      zoom: 'wheel!',
    },
    bind: 'scales',
  };
  const withParam = (u: Record<string, unknown>): Record<string, unknown> => ({
    ...u,
    params: [...(Array.isArray(u['params']) ? u['params'] : []), param],
  });
  if (unit === spec) return withParam(spec);
  return { ...spec, layer: [withParam(unit), ...layers!.slice(1)] };
}

/**
 * Two fingers on a zoomable chart zoom it: Vega-Lite zooms on the wheel alone, so their spread is
 * handed to it as wheel events at their middle (its zoom is `1.001 ^ deltaY`), and their moves are
 * kept from its pan. Returns what removes the listeners.
 */
export function pinchToWheel(el: HTMLElement): () => void {
  const touches = new Map<number, { x: number; y: number }>();
  let spread = 0;
  const measure = (): { d: number; x: number; y: number } => {
    const [a, b] = [...touches.values()];
    return { d: Math.hypot(a.x - b.x, a.y - b.y), x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 };
  };
  const down = (e: PointerEvent): void => {
    if (e.pointerType !== 'touch') return;
    touches.set(e.pointerId, { x: e.clientX, y: e.clientY });
    if (touches.size === 2) spread = measure().d;
  };
  const move = (e: PointerEvent): void => {
    if (!touches.has(e.pointerId)) return;
    touches.set(e.pointerId, { x: e.clientX, y: e.clientY });
    if (touches.size < 2) return;
    e.stopPropagation();
    const now = measure();
    if (spread > 0 && now.d > 0) {
      const deltaY = -Math.log(now.d / spread) / Math.log(1.001);
      // At the element under the fingers' middle: Vega-Lite takes a zoom only on its own view's marks.
      const under = document.elementFromPoint(now.x, now.y);
      const target = under && el.contains(under) ? under : (el.querySelector('svg') ?? el);
      target.dispatchEvent(
        new WheelEvent('wheel', { deltaY, clientX: now.x, clientY: now.y, bubbles: true, cancelable: true }),
      );
    }
    spread = now.d;
  };
  const up = (e: PointerEvent): void => {
    touches.delete(e.pointerId);
    spread = touches.size === 2 ? measure().d : 0;
  };
  el.addEventListener('pointerdown', down, true);
  el.addEventListener('pointermove', move, true);
  for (const type of ['pointerup', 'pointercancel'] as const) el.addEventListener(type, up, true);
  return () => {
    el.removeEventListener('pointerdown', down, true);
    el.removeEventListener('pointermove', move, true);
    for (const type of ['pointerup', 'pointercancel'] as const) el.removeEventListener(type, up, true);
  };
}

/**
 * The spec as it is drawn: parsed, refused if it reaches out, its look taken over. Exported for the
 * tests; the same checks the daemon makes, made again, because the app trusts no block.
 */
export function prepare(body: string, width: number, height = HEIGHT): Record<string, unknown> {
  const spec: unknown = JSON.parse(body);
  if (!spec || typeof spec !== 'object' || Array.isArray(spec)) throw new Error('the spec is not an object');
  checkSpec(spec as Record<string, unknown>);
  const out = { ...(spec as Record<string, unknown>) };
  delete out['config'];
  delete out['background'];
  delete out['padding'];
  delete out['$schema'];
  const composed = ['concat', 'hconcat', 'vconcat', 'facet', 'repeat'].some((k) => k in out);
  if (!composed) {
    out['width'] = Math.max(120, Math.floor(width));
    if (typeof out['height'] !== 'number' || height !== HEIGHT) out['height'] = height;
    out['autosize'] = { type: 'fit', contains: 'padding' };
  }
  return out;
}

/** The app's look, as a Vega-Lite config: ink on the page, hairlines, Plex Mono for every label. */
export function chartConfig(t: ThemeColours): Record<string, unknown> {
  const ramp = inkRamp(t);
  const label = {
    labelColor: t.muted,
    labelFont: t.mono,
    labelFontSize: 11,
    titleColor: t.faint,
    titleFont: t.mono,
    titleFontSize: 11,
    titleFontWeight: 500,
  };
  return {
    background: null,
    font: t.mono,
    padding: 4,
    view: { stroke: null },
    // Every mark answers a tap: with the spec's own tooltip, else with its encoded fields.
    mark: { color: t.text, tooltip: { content: 'encoding' } },
    arc: { stroke: t.bg, strokeWidth: 1 },
    rect: { color: t.text },
    line: { strokeWidth: 1.5 },
    point: { filled: true, size: 28 },
    range: {
      category: ramp,
      ordinal: ramp,
      ramp: [t.rule, t.text],
      heatmap: [t.fill, t.text],
      diverging: [t.faint, t.rule, t.text],
    },
    axis: {
      ...label,
      domainColor: t.ruleStrong,
      tickColor: t.ruleStrong,
      gridColor: t.rule,
      gridWidth: 1,
      tickSize: 4,
      labelPadding: 4,
    },
    axisX: { labelAngle: 0 },
    legend: { ...label, symbolStrokeColor: t.text, orient: 'bottom', direction: 'horizontal' },
    header: { labelColor: t.muted, labelFont: t.mono, titleColor: t.faint, titleFont: t.mono },
    title: { color: t.text, font: t.sans, fontSize: 13, fontWeight: 600, anchor: 'start' },
    text: { color: t.text, font: t.mono },
  };
}
