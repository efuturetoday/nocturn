import { describe, expect, it } from 'vitest';
import { GATE_KINDS } from '../protocol/gate-kinds';
import { KINDS, kindLabel, kindQuestion } from './index';

describe('the kind register', () => {
  it('words every kind the daemon registers', () => {
    expect(GATE_KINDS.filter((k) => !KINDS.has(k))).toEqual([]);
  });

  it('words no kind the daemon does not register', () => {
    expect([...KINDS.keys()].filter((k) => !GATE_KINDS.includes(k))).toEqual([]);
  });

  it('gives every kind a label and a question', () => {
    for (const k of KINDS.values()) {
      expect(k.label, k.kind).not.toBe('');
      expect(k.ask(undefined), k.kind).toMatch(/\?$/);
      expect(k.ask('x'), k.kind).toMatch(/\?$/);
    }
  });

  it('falls back to the raw key for a kind this build does not know', () => {
    expect(kindLabel('brand.new')).toBe('brand.new');
    expect(kindQuestion('brand.new', 'x')).toBe('brand.new: x?');
    expect(kindQuestion('brand.new', undefined)).toBe('brand.new?');
  });
});
