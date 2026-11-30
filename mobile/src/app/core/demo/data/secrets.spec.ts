import { describe, it, expect } from 'vitest';
import type { ClientCommand, ServerEvent } from '../../protocol/nocturn-protocol';
import { DemoDaemon } from '../demo-daemon';

/** Run commands on a fresh daemon whose schedule drains in time order, and return what it said. */
function play(...cmds: ClientCommand[]): ServerEvent[] {
  const events: ServerEvent[] = [];
  const queue: { at: number; seq: number; fn: () => void }[] = [];
  let clock = 0;
  let order = 0;
  const daemon = new DemoDaemon({
    emit: (e) => events.push(e),
    schedule: (delayMs, fn) => queue.push({ at: clock + delayMs, seq: order++, fn }),
    now: () => Date.UTC(2026, 7, 7, 9, 0, 0) + clock,
  });
  for (const cmd of cmds) daemon.handle(cmd);
  while (queue.length) {
    queue.sort((a, b) => a.at - b.at || a.seq - b.seq);
    const next = queue.shift()!;
    clock = next.at;
    next.fn();
  }
  return events;
}

describe('the demo’s secrets', () => {
  it('lists secrets to choose from, never a value, and a server whose token is missing', () => {
    const events = play({ cmd: 'secret.list', ws: 'main' }, { cmd: 'mcp.list', ws: 'main' });
    const list = events.find((e) => e.type === 'secret.list')!;
    expect(list.items.some((c) => c.alias === 'portainer-api' && c.label === 'Portainer API')).toBe(true);
    expect(list.items.every((c) => !('value' in c))).toBe(true);
    const servers = events.find((e) => e.type === 'mcp.list')!;
    expect(servers.items.find((s) => s.name === 'portainer')?.needsCredential).toBe(true);
  });

  it('gives the server a secret, which then connects with it', () => {
    const events = play({ cmd: 'secret.bind', ws: 'main', consumer: 'portainer', alias: 'portainer-api' });
    expect(events.find((e) => e.type === 'secret.bound')).toMatchObject({
      consumer: 'portainer',
      alias: 'portainer-api',
    });
    const last = events.filter((e) => e.type === 'mcp.list').at(-1)!;
    expect(last.items.find((s) => s.name === 'portainer')).toMatchObject({
      state: 'connected',
      secret: 'portainer-api',
    });
  });

  it('gives a plugin’s key a secret, and its settings say which', () => {
    const events = play({
      cmd: 'secret.bind',
      ws: 'main',
      consumer: 'fuel-prices/apikey',
      alias: 'vault/tankerkoenig',
    });
    const s = events.filter((e) => e.type === 'plugin.settings').at(-1)!;
    expect(s.settings.credentials[0]).toMatchObject({ set: true, secret: 'vault/tankerkoenig' });
  });

  it('makes no secret: a value is not sample data', () => {
    const events = play({ cmd: 'secret.create', ws: 'main', name: 'x', value: 'v', hosts: ['h.example'] });
    expect(events).toEqual([{ type: 'error', text: 'secret.create: Making a secret is unavailable in demo mode.' }]);
  });
});
