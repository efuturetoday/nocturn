import { describe, expect, it } from 'vitest';
import { MAX_CHART_ROWS, checkSpec, inlineRows } from './chart-spec';
import { prepare } from './chart';

interface Bounds {
  refused: { name: string; spec: string; want: string }[];
  taken: string[];
}

/** The cases the daemon is tested with too (internal/show/show_test.go), so both check alike. */
async function bounds(): Promise<Bounds> {
  // The specs run in Node; the module name is built so the app's compiler does not look for its types.
  const fs = (await import(/* @vite-ignore */ ['node', 'fs'].join(':'))) as {
    readFileSync(p: string, e: string): string;
  };
  return JSON.parse(fs.readFileSync('../internal/show/testdata/chart-bounds.json', 'utf8')) as Bounds;
}

/** The fixture's <<NxROW>>: a JSON array of N copies of ROW. */
const expand = (spec: string): string =>
  spec.replace(/<<(\d+)x(.*?)>>/g, (_, n: string, row: string) => `[${Array(Number(n)).fill(row).join(',')}]`);

describe('a chart spec’s bounds', () => {
  it('refuses what would make rows, bins or ticks by the billion, naming what', async () => {
    const { refused } = await bounds();
    expect(refused.length).toBeGreaterThan(10);
    for (const c of refused) expect(() => prepare(expand(c.spec), 300), c.name).toThrow(c.want);
  });

  it('takes what models write: a density, a fold, a binned axis, a step with its extent', async () => {
    const { taken } = await bounds();
    for (const spec of taken) expect(() => prepare(spec, 300), spec).not.toThrow();
  });

  it('counts inline rows at their most, and the longest array a flatten could multiply by', () => {
    expect(inlineRows({ data: { values: [{ a: [1, 2, 3] }, { a: [] }] } })).toEqual({ rows: 2, longest: 3 });
    expect(inlineRows({ datasets: { x: [{}, {}], y: 'a,b\n1,2' } }).rows).toBe(2 + 4);
    const many = { mark: 'point', data: { values: Array(MAX_CHART_ROWS + 1).fill(0) } };
    expect(() => checkSpec(many)).toThrow('rows of data, at most');
  });
});
