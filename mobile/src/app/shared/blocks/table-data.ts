/**
 * A table block's body, read defensively: it is model output the daemon validated, but the app reads
 * it as if it had not been, and a malformed one is an error box, never a crash. Cells are drawn as
 * text (`textContent`), so nothing in one is markup.
 */

export type Cell = string | number | boolean | null;

export interface TableData {
  columns: string[];
  rows: Cell[][];
  /** Per column: every non-empty cell is a number, so the column is set right-aligned. */
  numeric: boolean[];
}

/** Parse a table body, or throw an error saying what is wrong with it. */
export function parseTable(body: string): TableData {
  const raw: unknown = JSON.parse(body);
  if (!raw || typeof raw !== 'object') throw new Error('not a table');
  const { columns, rows } = raw as { columns?: unknown; rows?: unknown };
  if (!Array.isArray(columns) || !columns.every((c) => typeof c === 'string')) throw new Error('no columns');
  if (!Array.isArray(rows)) throw new Error('no rows');
  const cells: Cell[][] = rows.map((r) => {
    if (!Array.isArray(r)) throw new Error('a row is not a list');
    return columns.map((_, i) => cellOf(r[i]));
  });
  const numeric = columns.map((_, i) => {
    const filled = cells.map((r) => r[i]).filter((c) => c !== null && c !== '');
    return filled.length > 0 && filled.every(isNumber);
  });
  return { columns: columns as string[], rows: cells, numeric };
}

function cellOf(v: unknown): Cell {
  if (v === undefined || v === null) return null;
  if (typeof v === 'string' || typeof v === 'number' || typeof v === 'boolean') return v;
  return String(v);
}

function isNumber(c: Cell): boolean {
  if (typeof c === 'number') return true;
  return typeof c === 'string' && /^[-+]?(\d[\d,_ ]*)?(\.\d+)?%?$/.test(c.trim()) && /\d/.test(c);
}

/** A cell as it is shown. */
export function cellText(c: Cell): string {
  if (c === null) return '';
  return String(c);
}

/** The table as CSV (RFC 4180), header first: what Download and Copy give. */
export function toCsv(t: Pick<TableData, 'columns' | 'rows'>): string {
  const line = (cells: Cell[]): string => cells.map((c) => quote(cellText(c))).join(',');
  return [line(t.columns), ...t.rows.map(line)].join('\r\n') + '\r\n';
}

function quote(s: string): string {
  // A cell a spreadsheet would read as a formula is defused with a leading quote mark.
  const safe = /^[=+\-@\t\r]/.test(s) && !/^[-+]?\d/.test(s) ? `'${s}` : s;
  return /[",\r\n]/.test(safe) ? `"${safe.replace(/"/g, '""')}"` : safe;
}
