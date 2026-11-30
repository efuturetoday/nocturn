import { describe, expect, it } from 'vitest';
import type { WidgetSize } from '../../core/protocol/nocturn-protocol';
import { panelRows } from './widget-panel';

const cell = (name: string, size: WidgetSize) => ({ name, size });

describe('the front panel', () => {
  it('stands two small widgets side by side, a wide or tall one across the line, and a small one without a small neighbour alone', () => {
    const rows = panelRows(
      [
        cell('a', 'small'),
        cell('b', 'small'),
        cell('c', 'wide'),
        cell('d', 'small'),
        cell('e', 'tall'),
        cell('f', 'small'),
        cell('g', 'small'),
        cell('h', 'small'),
      ],
      (c) => c.size,
    );

    expect(rows.map((r) => r.map((x) => x.name).join('+'))).toEqual(['a+b', 'c', 'd', 'e', 'f+g', 'h']);
  });
});
