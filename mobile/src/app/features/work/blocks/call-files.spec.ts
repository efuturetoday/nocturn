import { describe, expect, it } from 'vitest';
import { fileRows, sizeWord } from './call-files';

describe('a draft’s files as rows', () => {
  const files = [{ path: 'knowledge/recipes/lemon-tart.pdf' }, { ref: 'ab'.repeat(32), name: 'foto.jpg' }];

  it('shows what the daemon described: its name, type, size, origin and picture', () => {
    const rows = fileRows(files, [
      { name: 'lemon-tart.pdf', mime: 'application/pdf', size: 48_213 },
      { name: 'foto.jpg', mime: 'image/jpeg', size: 1_300_000, preview: 'ab'.repeat(32) },
    ]);
    expect(rows).toEqual([
      { kind: 'pdf', name: 'lemon-tart.pdf', sub: 'PDF · 47 KB · knowledge/recipes/lemon-tart.pdf' },
      { kind: 'img', name: 'foto.jpg', sub: 'JPEG · 1.2 MB', preview: 'ab'.repeat(32) },
    ]);
  });

  it('says why a file cannot go', () => {
    const [row] = fileRows([{ path: 'gone.pdf' }], [{ name: 'gone.pdf', size: 0, problem: 'not found' }]);
    expect(row).toMatchObject({ name: 'gone.pdf', problem: 'not found' });
  });

  it('shows the arguments’ own words until the daemon described this very list', () => {
    // An answer about a list of another length (one added since) is not paired by place.
    const rows = fileRows(files, [{ name: 'lemon-tart.pdf', mime: 'application/pdf', size: 1 }]);
    expect(rows.map((r) => [r.kind, r.name, r.sub])).toEqual([
      ['pdf', 'lemon-tart.pdf', 'knowledge/recipes/lemon-tart.pdf'],
      ['img', 'foto.jpg', ''],
    ]);
    expect(fileRows(files, null)[1]).not.toHaveProperty('preview');
  });

  it('words a size short', () => {
    expect([620, 1_843, 48_213, 1_300_000, 12_000_000].map(sizeWord)).toEqual([
      '620 B',
      '1.8 KB',
      '47 KB',
      '1.2 MB',
      '11 MB',
    ]);
  });
});
