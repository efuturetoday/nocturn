import { describe, expect, it } from 'vitest';
import type { Block } from '../../core/protocol/nocturn-protocol';
import { blockVersions, versionsOf } from './versions';

const block = (id: string, replaces?: string, kind = 'chart'): Block => ({ id, kind, body: '{}', replaces });
const turn = (...blocks: Block[]) => ({
  tools: [{ key: blocks[0]?.id ?? 'x', tool: 'show', running: false, depth: 0, blocks }],
});

describe('blockVersions', () => {
  it('groups a block with the ones that replace it, oldest first, whatever their kinds', () => {
    const v1 = block('aaaaaa');
    const other = block('bbbbbb');
    const v2 = block('cccccc', 'aaaaaa', 'table');
    const v3 = block('dddddd', 'cccccc');
    const versions = blockVersions([turn(v1), turn(other), turn(v2), turn(v3)]);
    expect(versionsOf(versions, v1)).toEqual([v1, v2, v3]);
    expect(versionsOf(versions, v3)).toBe(versionsOf(versions, v1));
    expect(versionsOf(versions, other)).toEqual([]);
  });

  it('joins a version that names any earlier one of the group to the same group', () => {
    const v1 = block('aaaaaa');
    const v2 = block('bbbbbb', 'aaaaaa');
    const v3 = block('cccccc', 'aaaaaa');
    expect(versionsOf(blockVersions([turn(v1, v2), turn(v3)]), v2)).toEqual([v1, v2, v3]);
  });

  it('leaves a block alone that names nothing shown before it, or has no id', () => {
    const orphan = block('aaaaaa', 'zzzzzz');
    const early = block('bbbbbb', 'cccccc');
    const later = block('cccccc');
    const old: Block = { kind: 'chart', body: '{}' };
    const versions = blockVersions([turn(orphan), turn(early), turn(later), turn(old)]);
    expect(versions.size).toBe(0);
    expect(versionsOf(versions, orphan)).toEqual([]);
    expect(versionsOf(versions, old)).toBe(versionsOf(versions, orphan));
  });
});
