import { describe, expect, it } from 'vitest';
import { parseTable, toCsv } from './table-data';

describe('parseTable', () => {
  it('reads columns and rows, and tells number columns', () => {
    const t = parseTable('{"columns":["city","rain","note"],"rows":[["Lisbon",12,"dry"],["Oslo","3.5",null]]}');
    expect(t.columns).toEqual(['city', 'rain', 'note']);
    expect(t.rows[1]).toEqual(['Oslo', '3.5', null]);
    expect(t.numeric).toEqual([false, true, false]);
  });

  it('pads a short row and refuses what is not a table', () => {
    expect(parseTable('{"columns":["a","b"],"rows":[["1"]]}').rows).toEqual([['1', null]]);
    expect(() => parseTable('[1]')).toThrow();
    expect(() => parseTable('{"columns":"a","rows":[]}')).toThrow(/columns/);
    expect(() => parseTable('{"columns":["a"],"rows":[1]}')).toThrow(/row/);
  });
});

describe('toCsv', () => {
  it('quotes what needs it and defuses what a spreadsheet would run', () => {
    const csv = toCsv({
      columns: ['name', 'sum'],
      rows: [
        ['Doe, "J"', 3],
        ['=HYPERLINK("https://evil.example")', -2],
        ['@x', null],
      ],
    });
    expect(csv).toBe('name,sum\r\n"Doe, ""J""",3\r\n"\'=HYPERLINK(""https://evil.example"")",-2\r\n\'@x,\r\n');
  });
});
