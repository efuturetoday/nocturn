import { describe, expect, it } from 'vitest';
import { VIEW_SIZES } from '../../core/protocol/view-sizes';
import { BLOCK_KINDS, sizeOf } from './registry';

describe('the block registry’s sizes', () => {
  it('offers each live view at the sizes the daemon’s view kinds declare, with the same default', () => {
    for (const [view, declared] of Object.entries(VIEW_SIZES)) {
      const k = BLOCK_KINDS[view];
      expect(k, view).toBeTruthy();
      expect([...k.sizes], view).toEqual([...declared.sizes]);
      expect(k.size, view).toBe(declared.size);
    }
  });

  it('has every kind’s default among its sizes', () => {
    for (const [kind, k] of Object.entries(BLOCK_KINDS)) expect(k.sizes, kind).toContain(k.size);
  });

  it('draws a size the kind refuses, or none, at the kind’s default', () => {
    expect(sizeOf('list', 'tall')).toBe('tall');
    expect(sizeOf('list', 'small')).toBe('wide');
    expect(sizeOf('stat')).toBe('small');
    expect(sizeOf('map', 'small')).toBe('wide');
  });
});
