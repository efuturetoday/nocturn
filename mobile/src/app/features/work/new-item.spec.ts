import { describe, expect, it } from 'vitest';
import { instantOf } from './new-item';

describe('a new item’s time', () => {
  const now = new Date(2026, 10, 30, 15, 20).getTime();

  it('is a day from today at a time of day', () => {
    expect(new Date(instantOf('1', '08:00', now)).getTime()).toBe(new Date(2026, 11, 1, 8, 0).getTime());
    expect(new Date(instantOf('0', '21:00', now)).getTime()).toBe(new Date(2026, 10, 30, 21, 0).getTime());
  });

  it('is nothing without a day', () => {
    expect(instantOf('', '08:00', now)).toBe('');
  });
});
