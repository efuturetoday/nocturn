import { describe, expect, it } from 'vitest';
import {
  channelKeys,
  colourOf,
  columnAt,
  columns,
  nearestColumn,
  nearestMark,
  numberText,
  placeReadout,
  readAxis,
  readColumn,
  readoutOf,
  readoutText,
  scaleLabel,
  scenePoints,
  snapper,
  timeStep,
  timeText,
  valueText,
  type ScaleLike,
  type SceneMark,
} from './readout';

/** A scene as Vega builds it: a root group holding a group at (10, 5) with its marks. */
const scene = (...marks: SceneMark[]): SceneMark => ({
  marktype: 'group',
  items: [{ x: 10, y: 5, items: marks }],
});

const bars: SceneMark = {
  marktype: 'rect',
  items: [
    { x: 0, y: 50, width: 20, height: 50, tooltip: { month: 'Jan', mm: 99 } },
    { x: 30, y: 80, width: 20, height: 20, tooltip: { month: 'Feb', mm: 13 } },
  ],
};

const line: SceneMark = {
  marktype: 'line',
  items: [
    { x: 0, y: 40, tooltip: { month: 'Jan', mm: 99 } },
    { x: 50, y: 90, tooltip: { month: 'Feb', mm: 13 } },
    { x: 100, y: 60, tooltip: { month: 'Mar', mm: 57 } },
  ],
};

describe('nearestMark', () => {
  it('takes the bar a tap is inside, and points at the middle of its top', () => {
    expect(nearestMark(scene(bars), 10 + 35, 5 + 95)).toEqual({
      value: { month: 'Feb', mm: 13 },
      x: 10 + 40,
      y: 5 + 80,
    });
  });

  it('takes the nearest point of a line within a fingertip, not the path under the finger', () => {
    const hit = nearestMark(scene(line), 10 + 58, 5 + 80);
    expect(hit?.value).toEqual({ month: 'Feb', mm: 13 });
    expect([hit?.x, hit?.y]).toEqual([60, 95]);
  });

  it('answers nothing for a tap away from every mark, or on marks without a tooltip', () => {
    expect(nearestMark(scene(line), 10 + 50, 5 + 0)).toBeNull();
    expect(nearestMark(scene({ marktype: 'symbol', items: [{ x: 0, y: 0 }] }), 10, 5)).toBeNull();
  });

  it('takes the slice of a pie a tap is inside, by its angle from twelve o’clock', () => {
    const pie: SceneMark = {
      marktype: 'arc',
      items: [
        { x: 50, y: 50, startAngle: 0, endAngle: Math.PI, innerRadius: 0, outerRadius: 40, tooltip: 'right half' },
        { x: 50, y: 50, startAngle: Math.PI, endAngle: 2 * Math.PI, innerRadius: 0, outerRadius: 40, tooltip: 'left' },
      ],
    };
    expect(nearestMark(scene(pie), 10 + 30, 5 + 50)?.value).toBe('left');
    expect(nearestMark(scene(pie), 10 + 70, 5 + 60)?.value).toBe('right half');
    expect(nearestMark(scene(pie), 10 + 50, 5 + 95)).toBeNull();
  });
});

describe('readoutOf', () => {
  it('reads Vega-Lite’s tooltip object as lines, its title as the heading', () => {
    expect(readoutOf({ title: 'Porto', month: 'Jan', mm: 159.00000001 })).toEqual({
      title: 'Porto',
      rows: [
        { key: 'month', value: 'Jan' },
        { key: 'mm', value: '159' },
      ],
    });
  });

  it('reads a single value as one line without a label', () => {
    expect(readoutOf(42)).toEqual({ title: '', rows: [{ key: '', value: '42' }] });
    expect(readoutOf(['a', 2])).toEqual({ title: '', rows: [{ key: '', value: 'a, 2' }] });
  });
});

describe('placeReadout', () => {
  const box = { width: 100, height: 40 };
  const bounds = { width: 300, height: 200 };
  const area = { left: 30, top: 5, width: 270, height: 150 };

  it('stands beside a vertical rule at the top of the plot, on its right', () => {
    expect(placeReadout({ rule: { axis: 'x', at: 120 }, area, marks: [] }, box, bounds)).toEqual({
      left: 128,
      top: 5,
      flipped: false,
    });
  });

  it('flips to the rule’s left near the right edge, and stays inside the chart', () => {
    expect(placeReadout({ rule: { axis: 'x', at: 250 }, area, marks: [] }, box, bounds)).toEqual({
      left: 142,
      top: 5,
      flipped: true,
    });
    const wide = { width: 280, height: 40 };
    expect(placeReadout({ rule: { axis: 'x', at: 150 }, area, marks: [] }, wide, bounds).left).toBe(0);
  });

  it('stands under a horizontal rule at the plot’s right end, over it near the bottom', () => {
    expect(placeReadout({ rule: { axis: 'y', at: 50 }, area, marks: [] }, box, bounds)).toEqual({
      left: 200,
      top: 58,
      flipped: false,
    });
    expect(placeReadout({ rule: { axis: 'y', at: 180 }, area, marks: [] }, box, bounds).top).toBe(132);
  });

  it('stands beside a mark read by itself, at its height', () => {
    expect(placeReadout({ rule: null, area, marks: [{ x: 60, y: 100 }] }, box, bounds)).toEqual({
      left: 68,
      top: 80,
      flipped: false,
    });
  });
});

/** A scale as Vega's: a function with its type, domain and band. */
function scale(
  type: string,
  domain: unknown[],
  map: (v: unknown) => number,
  extra: Partial<ScaleLike> = {},
): ScaleLike {
  return Object.assign((v: unknown) => map(v), { type, domain: () => domain, ...extra });
}
const band = scale('band', ['Jan', 'Feb'], (v) => (v === 'Jan' ? 0 : 50), { bandwidth: () => 40 });
const linear = scale('linear', [0, 100], (v) => v as number, { invert: (px) => px });

describe('readAxis', () => {
  it('reads lines, areas, bars and points along x', () => {
    expect(readAxis({ mark: 'line' }, linear, linear)).toBe('x');
    expect(readAxis({ mark: 'bar' }, band, linear)).toBe('x');
    expect(readAxis({ layer: [{ mark: 'area' }, { mark: 'rule' }] }, linear, linear)).toBe('x');
  });

  it('reads bars of categories laid along y along y', () => {
    expect(readAxis({ mark: 'bar' }, linear, band)).toBe('y');
  });

  it('reads by the mark where an x means nothing: a pie, a heatmap, views side by side', () => {
    expect(readAxis({ mark: { type: 'arc' } }, null, null)).toBeNull();
    expect(readAxis({ mark: 'rect' }, linear, linear)).toBeNull();
    expect(readAxis({ mark: 'square' }, band, band)).toBeNull();
    expect(readAxis({ hconcat: [{ mark: 'line' }] }, null, null)).toBeNull();
    expect(readAxis({ mark: 'line', encoding: { row: { field: 'a' } } }, linear, linear)).toBeNull();
    expect(readAxis({ layer: [{ mark: 'arc' }, { mark: 'text' }] }, null, null)).toBeNull();
  });

  it('keeps bars with their labels along x', () => {
    expect(readAxis({ layer: [{ mark: 'bar' }, { mark: 'text' }] }, band, linear)).toBe('x');
  });
});

/** Two series as Vega-Lite draws a line chart: a path group per series, its points the items. */
const lines: SceneMark = scene(
  {
    marktype: 'group',
    items: [
      {
        items: [
          {
            marktype: 'line',
            items: [
              { x: 0, y: 40, stroke: '#eee', tooltip: { time: 'Nov 30, 2026', '°C': '7.333333', kind: 'max' } },
              { x: 50, y: 30, stroke: '#eee', tooltip: { time: 'Nov 30, 2026', '°C': '8', kind: 'max' } },
            ],
          },
        ],
      },
      {
        items: [
          {
            marktype: 'line',
            items: [
              { x: 0, y: 90, stroke: '#888', tooltip: { time: 'Nov 30, 2026', '°C': '2', kind: 'min' } },
              { x: 50.2, y: 80, stroke: '#888', tooltip: { time: 'Nov 30, 2026', '°C': '3', kind: 'min' } },
            ],
          },
        ],
      },
    ],
  },
  {
    marktype: 'symbol',
    items: [{ x: 0, y: 40, fill: '#eee', tooltip: { time: 'Nov 30, 2026', '°C': '7.333333', kind: 'max' } }],
  },
);
const lineSpec = {
  mark: { type: 'line', point: true },
  encoding: {
    x: { field: 'time', type: 'temporal' },
    y: { field: 'temp', type: 'quantitative', title: '°C' },
    color: { field: 'kind', type: 'nominal' },
  },
};

describe('a column', () => {
  const points = scenePoints(lines);
  const snap = snapper(linear);

  it('is every x the data has, inside the plot, in order', () => {
    expect(columns(points, 'x', snap, [0, 100])).toEqual([10, 60]);
    expect(columns(points, 'x', snap, [0, 40])).toEqual([10]);
    expect(nearestColumn([10, 60], 44)).toBe(60);
    expect(nearestColumn([], 44)).toBeNull();
  });

  it('holds every series drawn at its x, to half a pixel', () => {
    expect(columnAt(points, 'x', snap, 60).map((p) => p.item.tooltip)).toEqual([
      expect.objectContaining({ kind: 'max', '°C': '8' }),
      expect.objectContaining({ kind: 'min', '°C': '3' }),
    ]);
  });

  it('reads as the x, then a line per series by its name, in its colour; a line and its point are one', () => {
    const read = columnAt(points, 'x', snap, 10);
    const keys = channelKeys(lineSpec, 'x');
    expect(readColumn(read, keys, 'Mon 30 Nov 14:00')).toEqual({
      title: 'Mon 30 Nov 14:00',
      rows: [
        { key: 'max', value: '7.33333', colour: '#eee' },
        { key: 'min', value: '2', colour: '#888' },
      ],
    });
    expect(readColumn(read, keys, null, true).rows.map((r) => r.value)).toEqual(['7.3', '2']);
    expect(readColumn(read, keys, null).title).toBe('Nov 30, 2026');
  });

  it('snaps bars grouped side by side to their category', () => {
    const bars: SceneMark = scene({
      marktype: 'rect',
      items: [
        { x: 0, y: 10, width: 20, height: 90, fill: '#eee', tooltip: { m: 'Jan', v: '3', k: 'a' } },
        { x: 20, y: 30, width: 20, height: 70, fill: '#888', tooltip: { m: 'Jan', v: '5', k: 'b' } },
        { x: 50, y: 50, width: 20, height: 50, fill: '#eee', tooltip: { m: 'Feb', v: '4', k: 'a' } },
      ],
    });
    const pts = scenePoints(bars);
    const s = snapper(band);
    expect(columns(pts, 'x', s, [0, 100])).toEqual([20, 70]);
    const keys = channelKeys(
      {
        mark: 'bar',
        encoding: { x: { field: 'm' }, xOffset: { field: 'k' }, y: { field: 'v' }, color: { field: 'k' } },
      },
      'x',
    );
    expect(readColumn(columnAt(pts, 'x', s, 20), keys, null)).toEqual({
      title: 'Jan',
      rows: [
        { key: 'a', value: '3', colour: '#eee' },
        { key: 'b', value: '5', colour: '#888' },
      ],
    });
  });

  it('names a series without a series field by its value’s title, and cuts a long list', () => {
    const many: SceneMark = scene({
      marktype: 'symbol',
      items: Array.from({ length: 10 }, (_, i) => ({ x: 5, y: i, fill: '#eee', tooltip: { t: 1, [`s${i}`]: i } })),
    });
    const r = readColumn(scenePoints(many), channelKeys({ encoding: { x: { field: 't' } } }, 'x'), null);
    expect(r.title).toBe('1');
    expect(r.rows).toHaveLength(7);
    expect(r.rows[0]).toEqual({ key: 's0', value: '0', colour: '#eee' });
    expect(r.more).toBe(3);
    expect(readoutText(r)).toMatch(/^1: s0 0, s1 1, .*, 3 more$/);
  });
});

describe('channelKeys', () => {
  it('knows Vega-Lite’s own titles of a field and the spec’s tooltip titles', () => {
    const keys = channelKeys(
      {
        encoding: {
          x: { field: 'time', timeUnit: 'hours' },
          y: { field: 'mm', aggregate: 'sum' },
          color: { field: 'place' },
          tooltip: [{ field: 'place', title: 'Where' }],
        },
      },
      'x',
    );
    expect(keys.axis('time (hours)')).toBe(true);
    expect(keys.axis('Sum of mm')).toBe(false);
    expect(keys.series('Where')).toBe(true);
    expect(keys.series('place')).toBe(true);
    expect(keys.series('mm')).toBe(false);
  });

  it('takes a colour by the axis’s own field for no series', () => {
    const keys = channelKeys({ encoding: { x: { field: 'm' }, color: { field: 'm' } } }, 'x');
    expect(keys.series('m')).toBe(false);
  });
});

describe('the words of a readout', () => {
  it('writes numbers without float noise, fewer decimals in a cell', () => {
    expect(numberText(7.333333333)).toBe('7.33333');
    expect(numberText(7.333333333, true)).toBe('7.3');
    expect(numberText(1234.56, true)).toBe('1235');
    expect(numberText(0.012345, true)).toBe('0.012');
    expect(valueText('12.50', true)).toBe('12.5');
    expect(valueText('1,234.5', true)).toBe('1,234.5');
  });

  it('writes a time as fine as the data’s steps, shorter in a cell', () => {
    const at = new Date(2026, 10, 30, 14, 0).getTime();
    const hour = 3_600_000;
    expect(timeText(at, hour)).toBe('Mon 30 Nov 14:00');
    expect(timeText(at, hour, true)).toBe('14:00');
    expect(timeText(at, 24 * hour)).toBe('Mon 30 Nov');
    expect(timeText(at, 24 * hour, true)).toBe('Mon 30');
    expect(timeText(at, 30 * 24 * hour)).toBe('Nov 2026');
    expect(timeText(at, 400 * 24 * hour)).toBe('2026');
    expect(timeStep([3 * hour, hour, 2 * hour])).toBe(hour);
  });

  it('labels a column by its category, or the number there', () => {
    expect(scaleLabel(band, 70, 0)).toBe('Feb');
    expect(scaleLabel(linear, 12.3456789, 0, true)).toBe('12.3');
    const time = scale('time', [], () => 0, { invert: () => new Date(2026, 10, 30, 9, 0) });
    expect(scaleLabel(time, 0, 3_600_000, true)).toBe('09:00');
  });

  it('takes a series’ colour only when it is a plain colour', () => {
    const point = (marktype: string, fill: unknown, stroke?: unknown): ReturnType<typeof scenePoints>[number] => ({
      marktype,
      item: { fill, stroke },
      ox: 0,
      oy: 0,
    });
    expect(colourOf(point('line', undefined, '#e8e5de'))).toBe('#e8e5de');
    expect(colourOf(point('rect', 'rgb(1, 2, 3)'))).toBe('rgb(1, 2, 3)');
    expect(colourOf(point('rect', 'url(https://evil.example/x.png)'))).toBeNull();
    expect(colourOf(point('symbol', 'transparent', '#888'))).toBe('#888');
  });

  it('reads a mark by itself with its colour on the first line', () => {
    expect(readoutOf({ slice: 'a', share: 0.25 }, false, '#eee').rows[0]).toEqual({
      key: 'slice',
      value: 'a',
      colour: '#eee',
    });
  });
});
