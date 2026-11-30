import { describe, expect, it } from 'vitest';
import { deviceApproves, deviceKey, lastSeen, relativeTime } from './devices';

const NOW = Date.UTC(2026, 7, 7, 12, 0, 0);
const ago = (ms: number) => new Date(NOW - ms).toISOString();

describe('relativeTime', () => {
  it('reads as the value column does', () => {
    expect(relativeTime(ago(10_000), NOW)).toBe('now');
    expect(relativeTime(ago(20 * 60_000), NOW)).toBe('20 min');
    expect(relativeTime(ago(2 * 3_600_000), NOW)).toBe('2 h');
    expect(relativeTime(ago(30 * 3_600_000), NOW)).toBe('1 d');
    expect(relativeTime(ago(3 * 86_400_000), NOW)).toBe('3 d');
    expect(relativeTime(ago(30 * 86_400_000), NOW)).toBe('4 w');
    expect(relativeTime(undefined, NOW)).toBe('never');
  });
  it('says it as a sentence', () => {
    expect(lastSeen(ago(5_000), NOW)).toBe('Active now');
    expect(lastSeen(ago(3_600_000), NOW)).toBe('Last seen 1 h ago');
    expect(lastSeen(undefined, NOW)).toBe('Never connected');
  });
});

describe('device classes', () => {
  it('keys the kind column and says who cannot approve', () => {
    expect(deviceKey({ id: 'a', name: 'x', class: 'tool', added: '' })).toBe('cli');
    expect(deviceApproves({ id: 'a', name: 'x', class: 'agent', added: '' })).toBe(false);
    expect(deviceApproves({ id: 'a', name: 'x', class: 'app', added: '' })).toBe(true);
  });
});
