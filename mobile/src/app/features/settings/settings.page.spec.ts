import { describe, expect, it } from 'vitest';
import { grantLasts } from './settings.page';

describe('Settings: how long "for a while" lasts', () => {
  it('says the workspace’s own setting, as an approval says it', () => {
    expect(grantLasts(30 * 60_000)).toBe('30 min');
    expect(grantLasts(90 * 60_000)).toBe('1 h 30');
    expect(grantLasts(4 * 60 * 60_000)).toBe('4 h');
  });

  it('keeps the daemon’s default when the workspace list does not say', () => {
    expect(grantLasts(undefined)).toBe('2 h');
    expect(grantLasts(0)).toBe('2 h');
  });
});
