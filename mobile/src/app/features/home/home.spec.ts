import { describe, expect, it } from 'vitest';
import type { Chat } from '../../core/protocol/nocturn-protocol';
import { approvalLine, atHand, finishedRuns, whenLabel } from './home.page';
import { glow, sweeping, SWEEPS } from './field';

const now = new Date(2026, 10, 29, 16, 40).getTime();

describe('the start page', () => {
  it('keys a chat by its time today, its weekday this week, its date before', () => {
    expect(whenLabel(new Date(2026, 10, 29, 9, 5).toISOString(), now)).toBe('09:05');
    expect(whenLabel(new Date(2026, 10, 24, 9, 5).toISOString(), now)).toBe('Tue');
    expect(whenLabel(new Date(2026, 9, 12, 9, 5).toISOString(), now)).toBe('12 Oct');
  });

  it('says what an approval asks for', () => {
    const p = { id: 'a', kind: 'net', tool: 'http_write', target: 'api.github.com', options: [] };
    expect(approvalLine([p])).toBe('http_write → api.github.com');
    expect(approvalLine([p, { ...p, id: 'b' }])).toBe('http_write → api.github.com and 1 more');
    expect(approvalLine([])).toBe('');
  });

  it('lists the runs that finished since they were looked at, newest first', () => {
    const run = (id: string, updated: string, read?: string): Chat => ({
      id,
      name: id,
      source: 'agent',
      created: '2026-11-29T06:00:00Z',
      updated,
      read,
      turns: 1,
    });
    const chats = [
      run('seen', '2026-11-29T07:00:00Z', '2026-11-29T07:00:00Z'),
      run('old', '2026-11-29T07:00:00Z', '2026-11-29T06:00:00Z'),
      run('new', '2026-11-29T08:00:00Z'),
      { ...run('mine', '2026-11-29T09:00:00Z'), source: 'user' as const },
    ];
    expect(finishedRuns(chats).map((c) => c.id)).toEqual(['new', 'old']);
  });

  it('offers what the workspace has: connected servers by their tools, then enabled skills', () => {
    const servers = [
      { name: 'github', state: 'connected', tools: 12 },
      { name: 'portainer', state: 'connected', tools: 30 },
      { name: 'notion', state: 'needs-auth', tools: 0 },
    ];
    const skills = [
      { name: 'release-notes', enabled: true },
      { name: 'off', enabled: false },
    ];
    expect(atHand(servers, skills).map((h) => `${h.kind}:${h.label}`)).toEqual([
      'mcp:portainer',
      'mcp:github',
      'skill:release-notes',
    ]);
    expect(atHand(servers, skills, 1)).toHaveLength(1);
  });

  it('lights a dot behind the sweep and lets it fade', () => {
    expect(glow(-1)).toBe(0);
    expect(glow(0)).toBe(1);
    expect(glow(45)).toBeCloseTo(0.5);
    expect(glow(1000)).toBe(0);
  });

  it('sweeps once a showing, inside the five seconds WCAG 2.2.2 allows motion to run unasked, then rests', () => {
    expect(SWEEPS * 4000).toBeLessThanOrEqual(5000);
    expect(sweeping(0, 4000)).toBe(true);
    expect(sweeping(3999, 4000)).toBe(true);
    expect(sweeping(4000, 4000)).toBe(false);
    expect(sweeping(60_000, 4000)).toBe(false);
    expect(sweeping(-1, 4000)).toBe(false);
    expect(sweeping(7000, 4000, 2)).toBe(true);
  });
});
