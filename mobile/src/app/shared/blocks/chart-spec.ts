/**
 * What a chart's spec may reach and make, checked before Vega sees it (ADR-33). The daemon makes the
 * same checks (`internal/show/chartspec.go`); the app makes them again because it trusts no block.
 * Vega runs on the app's own thread, so a spec that makes rows, bins or ticks by the billion would
 * freeze the app each time its chat is opened.
 */

/** The most rows a spec's data may come to after its transforms, counted at their most. */
export const MAX_CHART_ROWS = 100_000;
/** The most points one transform or axis may make: density and quantile points, bins, ticks. */
export const MAX_CHART_STEPS = 1000;

/** Data Vega-Lite makes rather than reads, as large as a number in the spec says. */
const GENERATORS = new Set(['sequence', 'sphere', 'graticule']);
/** Keys that hold expressions (or, under filter, the logical composition of some). */
const EXPR_KEYS = new Set(['calculate', 'filter', 'expr', 'test', 'signal', 'update']);
/** Expression functions that make an array or a string as long as a number says. */
const GROWING = /\b(sequence|pad)\s*\(/;

type Json = Record<string, unknown>;
const isObject = (v: unknown): v is Json => !!v && typeof v === 'object' && !Array.isArray(v);

/**
 * Throw if the spec (inline data aside) names a URL or a link, generates data, grows by a number in
 * an expression, has more bins, ticks or transform points than `MAX_CHART_STEPS`, or transforms that
 * bring its rows past `MAX_CHART_ROWS`. Inline data is not the spec's structure: a field may be
 * called url.
 */
export function checkSpec(spec: Json): void {
  const { rows, longest } = inlineRows(spec);
  if (rows > MAX_CHART_ROWS)
    throw new Error(`spec: ${rows} rows of data, at most ${MAX_CHART_ROWS}: show fewer (aggregate, or the top ones)`);
  walk('spec', spec, rows, false, Math.max(longest, 1));
}

function walk(path: string, v: unknown, rows: number, expr: boolean, longest: number): void {
  if (Array.isArray(v)) {
    v.forEach((c, i) => walk(`${path}[${i}]`, c, rows, expr, longest));
    return;
  }
  if (typeof v === 'string') {
    const grows = expr ? GROWING.exec(v) : null;
    if (grows) throw new Error(`${path}: ${grows[1]}() makes as much as a number says; it is not taken`);
    return;
  }
  if (!isObject(v)) return;
  if (Array.isArray(v['transform'])) rows = transforms(`${path}.transform`, v['transform'], rows, longest);
  for (const k of Object.keys(v).sort()) {
    const c = v[k];
    const at = `${path}.${k}`;
    if (k === 'url') throw new Error(`${at}: nothing is fetched`);
    if (k === 'href') throw new Error(`${at}: links are not shown`);
    if (k === 'values' || k === 'datasets') continue;
    if (GENERATORS.has(k)) throw new Error(`${at}: generated data is not taken; put the rows in "values"`);
    if (k === 'bin') checkBin(at, c);
    if (k === 'tickCount') count(at, c, 'a number of ticks');
    if (k === 'keyvals' && !Array.isArray(c))
      throw new Error(`${at}: a list of keys; a generated sequence is not taken`);
    // In an encoding, impute fills the cross product of its keys and the other channels' groups.
    if (k === 'impute' && isObject(c)) checkRows(at, rows * (rows + listLength(c['keyvals'])));
    walk(at, c, rows, expr || EXPR_KEYS.has(k), longest);
  }
}

/** The rows a view's transforms may come to; throws for those that make too many. */
function transforms(path: string, list: unknown[], rows: number, longest: number): number {
  list.forEach((t, i) => {
    if (!isObject(t)) return;
    const at = `${path}[${i}]`;
    const grouped = listLength(t['groupby']) > 0 ? rows : 1;
    if (t['flatten'] != null) rows *= longest;
    else if (t['fold'] != null) rows *= Math.max(listLength(t['fold']), 1);
    else if (t['density'] != null) {
      let points = 0;
      for (const k of ['steps', 'minsteps', 'maxsteps'])
        if (k in t) points = Math.max(points, count(`${at}.${k}`, t[k], 'a number of points'));
      rows = grouped * (points || 200); // Vega's own maxsteps
    } else if (t['quantile'] != null) {
      let points = 100; // Vega's own step, 0.01
      if (Array.isArray(t['probs'])) points = t['probs'].length;
      else if (typeof t['step'] === 'number') {
        if (t['step'] <= 0) throw new Error(`${at}.step: must be above 0`);
        points = Math.ceil(1 / t['step']);
      }
      if (points > MAX_CHART_STEPS) throw new Error(`${at}: ${points} quantiles, at most ${MAX_CHART_STEPS}`);
      rows = grouped * points;
    } else if (t['impute'] != null) {
      const keys = listLength(t['keyvals']);
      rows = grouped === 1 ? rows + keys : rows * (rows + keys);
    }
    checkRows(at, rows);
  });
  return rows;
}

/** Bins a spec would have by the billion: maxbins is bounded, a step needs the extent it divides. */
function checkBin(path: string, v: unknown): void {
  if (!isObject(v)) return;
  if ('maxbins' in v) count(`${path}.maxbins`, v['maxbins'], 'a number of bins');
  if ('steps' in v) throw new Error(`${path}.steps: not taken; set maxbins (at most ${MAX_CHART_STEPS})`);
  if (!('step' in v)) return;
  const step = v['step'];
  const ext = v['extent'];
  if (typeof step !== 'number' || step <= 0 || !Array.isArray(ext) || ext.length !== 2)
    throw new Error(`${path}.step: a step above 0 with the extent it divides ("extent": [lo, hi]), or maxbins instead`);
  const [lo, hi] = ext as unknown[];
  if (typeof lo !== 'number' || typeof hi !== 'number') throw new Error(`${path}.extent: two numbers`);
  const n = Math.abs(hi - lo) / step;
  if (n > MAX_CHART_STEPS) throw new Error(`${path}: ${Math.round(n)} bins, at most ${MAX_CHART_STEPS}: a larger step`);
}

/** A count the spec gives (ticks, bins, points): a number up to `MAX_CHART_STEPS`. */
function count(path: string, v: unknown, what: string): number {
  if (typeof v !== 'number' || !(v >= 0)) throw new Error(`${path}: ${what}, at most ${MAX_CHART_STEPS}`);
  if (v > MAX_CHART_STEPS) throw new Error(`${path}: ${v}, at most ${MAX_CHART_STEPS}`);
  return v;
}

function checkRows(path: string, rows: number): void {
  if (rows > MAX_CHART_ROWS)
    throw new Error(
      `${path}: may make ${Math.round(rows)} rows, at most ${MAX_CHART_ROWS}: show fewer, or aggregate first`,
    );
}

const listLength = (v: unknown): number => (Array.isArray(v) ? v.length : 0);

/**
 * The rows of every `values` and `datasets` in the spec, conservatively (text is a row every two
 * characters, an object a row per value in it), and the longest array inside a row.
 */
export function inlineRows(v: unknown): { rows: number; longest: number } {
  let rows = 0;
  let longest = 0;
  const add = (r: { rows: number; longest: number }): void => {
    rows += r.rows;
    longest = Math.max(longest, r.longest);
  };
  if (Array.isArray(v)) v.forEach((c) => add(inlineRows(c)));
  else if (isObject(v))
    for (const [k, c] of Object.entries(v)) {
      if (k === 'values') add(dataRows(c));
      else if (k === 'datasets' && isObject(c)) Object.values(c).forEach((set) => add(dataRows(set)));
      else add(inlineRows(c));
    }
  return { rows, longest };
}

function dataRows(v: unknown): { rows: number; longest: number } {
  if (Array.isArray(v)) return { rows: v.length, longest: longestOf(v) };
  if (typeof v === 'string') return { rows: Math.floor(v.length / 2) + 1, longest: 0 };
  return { rows: countValues(v), longest: longestArray(v) };
}

function longestArray(v: unknown): number {
  if (Array.isArray(v)) return Math.max(v.length, longestOf(v));
  if (isObject(v)) return longestOf(Object.values(v));
  return 0;
}

/** The longest array inside any of `list` (a fold, not a spread: a spread of many rows overflows). */
const longestOf = (list: unknown[]): number => list.reduce<number>((n, c) => Math.max(n, longestArray(c)), 0);

function countValues(v: unknown): number {
  if (Array.isArray(v)) return v.reduce<number>((n, c) => n + countValues(c), 1);
  if (isObject(v)) return Object.values(v).reduce<number>((n, c) => n + countValues(c), 1);
  return 1;
}
