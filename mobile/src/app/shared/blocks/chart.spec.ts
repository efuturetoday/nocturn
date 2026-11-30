import { describe, expect, it } from 'vitest';
import { ZOOM_PARAM, chartConfig, chartReader, prepare, zoomable } from './chart';
import type { ThemeColours } from '../tokens';
import { inkRamp } from './ink';
import type { ScaleLike, SceneMark } from './readout';

const THEME: ThemeColours = {
  dark: true,
  bg: '#0c0d0d',
  surface: '#151616',
  fill: '#242525',
  text: '#e8e5de',
  muted: '#a6a39c',
  faint: '#858379',
  rule: '#242525',
  ruleStrong: '#3a3b3b',
  sans: 'Plex',
  mono: 'Plex Mono',
};

describe('prepare', () => {
  it('takes the look over: no config, background or padding of the model’s, the box’s width', () => {
    const spec = prepare(
      '{"mark":"bar","config":{"background":"red"},"background":"red","padding":40,"width":900}',
      300,
    );
    expect(spec['config']).toBeUndefined();
    expect(spec['background']).toBeUndefined();
    expect(spec['padding']).toBeUndefined();
    expect(spec['width']).toBe(300);
    expect(spec['height']).toBe(200);
  });

  it('refuses anything that would be fetched or opened, wherever it sits', () => {
    expect(() => prepare('{"mark":"bar","data":{"url":"https://evil.example/x.json"}}', 300)).toThrow(
      /nothing is fetched/,
    );
    expect(() => prepare('{"layer":[{"mark":"image","encoding":{"url":{"field":"u"}}}]}', 300)).toThrow(/layer\[0\]/);
    expect(() => prepare('{"mark":"bar","encoding":{"href":{"field":"a"}}}', 300)).toThrow(/links/);
    expect(() => prepare('[1,2]', 300)).toThrow(/object/);
  });

  it('leaves inline data alone: a field may be called url', () => {
    expect(() => prepare('{"mark":"point","data":{"values":[{"url":"https://example.org"}]}}', 300)).not.toThrow();
  });
});

describe('chartConfig', () => {
  it('draws in ink: series in the steps of the text colour, never a hue', () => {
    const cfg = chartConfig(THEME) as {
      range: { category: string[] };
      background: unknown;
      axis: { labelFont: string };
    };
    expect(cfg.range.category).toEqual(inkRamp(THEME));
    expect(cfg.background).toBeNull();
    expect(cfg.axis.labelFont).toBe('Plex Mono');
  });
});

describe('tooltips for a tap', () => {
  it('gives every mark of a spec without tooltips one made from its encoded fields', async () => {
    const vegaLite = await import('vega-lite');
    const spec = prepare(
      JSON.stringify({
        data: { values: [{ month: 'Jan', mm: 99 }] },
        mark: 'bar',
        encoding: { x: { field: 'month', type: 'ordinal' }, y: { field: 'mm', type: 'quantitative' } },
      }),
      300,
    );
    const compiled = vegaLite.compile(spec as never, { config: chartConfig(THEME) as never }).spec as {
      marks: { encode: { update: { tooltip?: { signal: string } } } }[];
    };
    const tooltip = compiled.marks[0].encode.update.tooltip?.signal ?? '';
    expect(tooltip).toContain('month');
    expect(tooltip).toContain('mm');
  });
});

describe('zoomable', () => {
  const series = {
    data: { values: [] },
    encoding: { x: { field: 't', type: 'temporal' }, y: { field: 'v', type: 'quantitative' } },
  };

  it('binds a single view’s continuous axes to a pan and zoom', () => {
    const spec = zoomable({ ...series, mark: 'line' }) as {
      params: { name: string; bind: string; select: { encodings: string[] } }[];
    };
    expect(spec.params).toHaveLength(1);
    expect(spec.params[0]).toMatchObject({ name: ZOOM_PARAM, bind: 'scales', select: { encodings: ['x', 'y'] } });
  });

  it('binds only the continuous one, and a layer on its first layer', () => {
    const spec = zoomable({
      data: { values: [] },
      encoding: { x: { field: 'm', type: 'ordinal' }, y: { field: 'v', type: 'quantitative' } },
      layer: [{ mark: 'bar' }, { mark: 'rule' }],
    }) as { layer: { params?: { select: { encodings: string[] } }[] }[] };
    expect(spec.layer[0].params?.[0].select.encodings).toEqual(['y']);
    expect(spec.layer[1].params).toBeUndefined();
  });

  it('leaves charts of categories and composed views alone', () => {
    expect(zoomable({ mark: 'bar', encoding: { x: { field: 'a', type: 'nominal' } } })).toBeNull();
    expect(zoomable({ hconcat: [{ ...series, mark: 'line' }] })).toBeNull();
  });

  it('compiles: Vega-Lite takes the param as written', async () => {
    const vegaLite = await import('vega-lite');
    const spec = zoomable(prepare(JSON.stringify({ ...series, mark: 'line' }), 300))!;
    const compiled = vegaLite.compile(spec as never).spec as { signals?: { name: string }[] };
    expect(compiled.signals?.some((s) => s.name.startsWith(ZOOM_PARAM))).toBe(true);
  });
});

/** A chart drawn by Vega as the app draws it, without a screen, and what reads it. */
async function readChart(spec: Record<string, unknown>, compact = false) {
  const [vega, vegaLite, interpreter] = await Promise.all([
    import('vega'),
    import('vega-lite'),
    import('vega-interpreter'),
  ]);
  const prepared = prepare(JSON.stringify(spec), 300);
  const compiled = vegaLite.compile(prepared as never, { config: chartConfig(THEME) as never }).spec;
  const view = new vega.View(vega.parse(compiled, undefined, { ast: true }), {
    renderer: 'none',
    expr: interpreter.expressionInterpreter,
  });
  await view.runAsync();
  const [ox, oy] = view.origin();
  const reader = chartReader(
    () => (view.scenegraph() as unknown as { root: SceneMark }).root,
    (name) => {
      try {
        return (view.scale(name) as unknown as ScaleLike | undefined) ?? null;
      } catch {
        return null;
      }
    },
    () => ({ left: ox, top: oy, clientX: ox, clientY: oy }),
    prepared,
    compact,
  );
  return { reader, ox, oy, view };
}

const hours = Array.from({ length: 24 }, (_, h) => ({
  time: new Date(2026, 10, 30, h).toISOString(),
  temp: 7 + Math.sin(h / 4) * 3.33333,
  kind: 'temp',
}));
/** The Home temperature widget's chart, as the demo makes it. */
const temperature = {
  mark: { type: 'line', interpolate: 'monotone' },
  encoding: {
    x: { field: 'time', type: 'temporal', title: null, axis: { format: '%H:%M' } },
    y: { field: 'temp', type: 'quantitative', title: '°C', scale: { zero: false } },
    color: { field: 'kind', type: 'nominal', legend: null },
  },
  data: { values: hours },
};

describe('reading a drawn chart', () => {
  it('reads a line along x: the hour from the scale, the series by its name, a rule at the column', async () => {
    const { reader, ox } = await readChart(temperature);
    expect(reader.reads).toBe('x');
    const first = reader.step(null, 1)!;
    expect(first.readout.title).toBe('Mon 30 Nov 00:00');
    expect(first.readout.rows).toEqual([{ key: 'temp', value: '7', colour: THEME.text }]);
    expect(first.rule).toEqual({ axis: 'x', at: ox });
    const next = reader.step(first, 1)!;
    expect(next.readout.title).toBe('Mon 30 Nov 01:00');
    expect(next.readout.rows[0].value).toBe(String(+(7 + Math.sin(1 / 4) * 3.33333).toPrecision(6)));
    expect(reader.step(next, -1)!.at).toBe(first.at);
    expect(reader.step(null, 'last')!.readout.title).toBe('Mon 30 Nov 23:00');
    expect(reader.step(null, -1)!.readout.title).toBe('Mon 30 Nov 23:00');
  });

  it('reads the column nearest the pointer, and shorter in a cell', async () => {
    const { reader, ox, oy } = await readChart(temperature, true);
    const width = 300 - ox - 4;
    const p = reader.probe(ox + (width * 2.4) / 23, oy + 10)!;
    expect(p.readout.title).toBe('02:00');
    expect(p.readout.rows[0].value).toBe(String(Math.round((7 + Math.sin(0.5) * 3.33333) * 10) / 10));
    expect(p.marks).toHaveLength(1);
    expect(p.area.left).toBe(ox);
  });

  it('reads every series of a column, a line and its points once', async () => {
    const values = [0, 1, 2].flatMap((d) => [
      { day: new Date(2026, 10, 30 + d, 12).toISOString(), temp: 10 + d, kind: 'max' },
      { day: new Date(2026, 10, 30 + d, 12).toISOString(), temp: 2 + d, kind: 'min' },
    ]);
    const { reader } = await readChart({
      mark: { type: 'line', point: true },
      encoding: {
        x: { field: 'day', type: 'temporal' },
        y: { field: 'temp', type: 'quantitative' },
        color: { field: 'kind', type: 'nominal' },
      },
      data: { values },
    });
    const p = reader.step(null, 1)!;
    expect(p.readout.title).toBe('Mon 30 Nov');
    expect(p.readout.rows.map((r) => [r.key, r.value])).toEqual([
      ['max', '10'],
      ['min', '2'],
    ]);
    expect(p.marks).toHaveLength(2);
    expect(new Set(p.readout.rows.map((r) => r.colour)).size).toBe(2);
  });

  const months = {
    values: [
      { m: 'Jan', v: 3, k: 'a' },
      { m: 'Jan', v: 5, k: 'b' },
      { m: 'Feb', v: 4, k: 'a' },
      { m: 'Feb', v: 1, k: 'b' },
    ],
  };

  it('reads stacked bars by their own values, not where they stack to', async () => {
    const { reader } = await readChart({
      data: months,
      mark: 'bar',
      encoding: {
        x: { field: 'm', type: 'nominal', sort: null },
        y: { aggregate: 'sum', field: 'v', type: 'quantitative' },
        color: { field: 'k' },
      },
    });
    const p = reader.step(null, 1)!;
    expect(p.readout.title).toBe('Jan');
    expect(p.readout.rows.map((r) => [r.key, r.value])).toEqual([
      ['a', '3'],
      ['b', '5'],
    ]);
  });

  it('reads bars laid along y along y', async () => {
    const { reader } = await readChart({
      data: months,
      mark: 'bar',
      encoding: {
        y: { field: 'm', type: 'nominal', sort: null },
        x: { field: 'v', type: 'quantitative' },
        color: { field: 'k' },
      },
    });
    expect(reader.reads).toBe('y');
    const p = reader.step(null, 'last')!;
    expect(p.rule?.axis).toBe('y');
    expect(p.readout.title).toBe('Feb');
    expect(p.readout.rows.map((r) => r.value)).toEqual(['4', '1']);
  });

  it('names layered series of different fields by their fields', async () => {
    const { reader } = await readChart({
      data: {
        values: [
          { x: 1, hi: 9, lo: 3 },
          { x: 2, hi: 8, lo: 4 },
        ],
      },
      encoding: { x: { field: 'x', type: 'quantitative' } },
      layer: [
        { mark: 'line', encoding: { y: { field: 'hi', type: 'quantitative' } } },
        { mark: 'area', encoding: { y: { field: 'lo', type: 'quantitative' } } },
      ],
    });
    const p = reader.step(null, 'last')!;
    expect(p.readout.title).toBe('2');
    expect(p.readout.rows.map((r) => [r.key, r.value])).toEqual([
      ['hi', '8'],
      ['lo', '4'],
    ]);
  });

  it('reads a pie and a heatmap by the mark, with its own fields', async () => {
    const pie = await readChart({
      data: {
        values: [
          { c: 'a', n: 1 },
          { c: 'b', n: 3 },
        ],
      },
      mark: 'arc',
      encoding: { theta: { field: 'n', type: 'quantitative' }, color: { field: 'c' } },
    });
    expect(pie.reader.reads).toBe('mark');
    const slice = pie.reader.step(null, 1)!;
    expect(slice.rule).toBeNull();
    expect(slice.readout.rows.map((r) => [r.key, r.value])).toEqual([
      ['n', '1'],
      ['c', 'a'],
    ]);
    expect(slice.readout.rows[0].colour).toBeTruthy();
    const at = slice.marks[0];
    expect(pie.reader.probe(at.x, at.y)?.at).toBe(0);

    const heat = await readChart({
      data: months,
      mark: 'rect',
      encoding: { x: { field: 'm' }, y: { field: 'k' }, color: { field: 'v', type: 'quantitative' } },
    });
    expect(heat.reader.reads).toBe('mark');
  });

  it('reads nothing where no mark carries a value', async () => {
    const { reader } = await readChart({ ...temperature, mark: { type: 'line', tooltip: null } });
    expect(reader.reads).toBeNull();
    expect(reader.probe(50, 50)).toBeNull();
  });
});
