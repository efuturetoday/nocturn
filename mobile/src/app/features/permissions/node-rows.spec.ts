import { describe, expect, it } from 'vitest';
import { evenRows } from './node.page';

const opt = (label: string) => ({ value: label, label });

describe('the host selector’s rows', () => {
  it('spread the cells evenly, never 2 / 1 / 3', () => {
    const labels = ['Any host', '*.home.example', 'api.example-flights.com', 'github.com', 'Other hosts'];
    const rows = evenRows(labels.map(opt));
    const sizes = rows.map((r) => r.length);
    expect(sizes.reduce((a, b) => a + b, 0)).toBe(5);
    expect(Math.max(...sizes) - Math.min(...sizes)).toBeLessThanOrEqual(1);
  });

  it('keeps short labels on one row', () => {
    expect(evenRows(['Any', 'a.cc', 'Other'].map(opt)).map((r) => r.length)).toEqual([3]);
  });
});
