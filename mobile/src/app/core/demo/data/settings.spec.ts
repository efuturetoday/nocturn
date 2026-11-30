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

function lastDevices(events: ServerEvent[]) {
  return events.filter((e) => e.type === 'device.list').at(-1)!;
}

describe('the demo’s devices', () => {
  it('lists this phone, a browser, the command line and two remote agents, and says which one is this device', () => {
    const list = lastDevices(play({ cmd: 'device.list' }));

    expect(list.devices.map((d) => d.class)).toEqual(['app', 'web', 'tool', 'agent', 'agent']);
    expect(list.devices.find((d) => d.id === list.self)?.class).toBe('app');
  });

  it('forgets another device and broadcasts the roster that is left', () => {
    const events = play({ cmd: 'device.forget', id: 'dv-browser' });

    expect(lastDevices(events).devices.map((d) => d.id)).not.toContain('dv-browser');
  });

  it('keeps the command line on forget, with a fresh credential', () => {
    const before = lastDevices(play({ cmd: 'device.list' })).devices.find((d) => d.class === 'tool')!;
    const after = lastDevices(play({ cmd: 'device.forget', id: before.id })).devices.find((d) => d.id === before.id)!;

    expect(after).toBeTruthy();
    expect(Date.parse(after.added)).toBeGreaterThan(Date.parse(before.added));
  });

  it('refuses to sign this device out in words, and leaves the roster alone', () => {
    const self = lastDevices(play({ cmd: 'device.list' })).self;
    const events = play({ cmd: 'device.forget', id: self }, { cmd: 'device.list' });

    expect(events.map((e) => e.type)).toEqual(['error', 'device.list']);
    expect(lastDevices(events).devices.map((d) => d.id)).toContain(self);
  });
});

describe('the demo’s SSH hosts', () => {
  it('lists the trusted host key with the key that logs in there, and forgets it', () => {
    const listed = play({ cmd: 'sshhost.list', ws: 'main' }).filter((e) => e.type === 'sshhost.list');
    expect(listed.at(-1)?.items.map((h) => h.host)).toEqual(['nas.home.example:2222']);
    expect(listed.at(-1)?.keys.map((k) => [k.alias, k.logins])).toEqual([
      ['vault/nas-admin', ['admin@nas.home.example:2222']],
    ]);

    const left = play({ cmd: 'sshhost.forget', ws: 'main', host: 'nas.home.example:2222' }).filter(
      (e) => e.type === 'sshhost.list',
    );
    expect(left.at(-1)?.items).toEqual([]);
    expect(left.at(-1)?.keys.length).toBe(1);
  });
});

describe('the demo’s mailbox', () => {
  it('shows one mailbox, edits it without a password, refuses one with a password, and removes it', () => {
    const shown = play({ cmd: 'mail.show', ws: 'main' }).filter((e) => e.type === 'mail.account');
    expect(shown.at(-1)?.mailbox?.user).toBe('ich@home.example');

    const edited = play({
      cmd: 'mail.setup',
      ws: 'main',
      user: 'ich@home.example',
      from: 'Ich <ich@home.example>',
      imap: 'imap.home.example:993',
      smtp: 'smtp.home.example:465',
    }).filter((e) => e.type === 'mail.account');
    expect(edited.at(-1)?.mailbox?.smtp).toBe('smtp.home.example:465');

    const refused = play({ cmd: 'mail.setup', ws: 'main', user: 'x@home.example', password: 'demo-mail-pw' });
    expect(refused.map((e) => e.type)).toEqual(['error']);
    expect(JSON.stringify(refused)).not.toContain('demo-mail-pw');

    const removed = play({ cmd: 'mail.remove', ws: 'main' }).filter((e) => e.type === 'mail.account');
    expect(removed.at(-1)?.mailbox).toBeUndefined();
  });
});

describe('the demo’s secret sources', () => {
  it('names Vaultwarden as the one provider, with its two forms', () => {
    const p = play({ cmd: 'secretsource.providers' }).filter((e) => e.type === 'secretsource.providers');
    expect(p.at(-1)?.items.map((x) => x.title)).toEqual(['Vaultwarden']);
    expect(p.at(-1)?.items[0].credentials.required?.length).toBe(4);
  });

  it('lists vault-home, syncs it and removes it', () => {
    const listed = play({ cmd: 'secretsource.list', ws: 'main' }).filter((e) => e.type === 'secretsource.list');
    expect(listed.at(-1)?.items.map((s) => [s.name, s.state])).toEqual([['vault-home', 'connected']]);

    const synced = play({ cmd: 'secretsource.sync', ws: 'main', name: 'vault-home' }).filter(
      (e) => e.type === 'secretsource.list',
    );
    expect(synced.at(-1)?.items[0].lastSync).toBe(new Date(Date.UTC(2026, 7, 7, 9, 0, 0)).toISOString());

    const left = play({ cmd: 'secretsource.remove', ws: 'main', name: 'vault-home' }).filter(
      (e) => e.type === 'secretsource.list',
    );
    expect(left.at(-1)?.items).toEqual([]);
  });

  it('renames a source, changes its collection and sync, the credentials not asked; a new server is refused', () => {
    const events = play({
      cmd: 'secretsource.update',
      ws: 'main',
      name: 'vault-home',
      newName: 'home',
      settings: { collection: 'family', organization: '' },
      sync: '1h',
    }).filter((e) => e.type === 'secretsource.list');
    const home = events.at(-1)?.items.find((s) => s.name === 'home');
    expect(home?.syncSeconds).toBe(3600);
    expect(home?.settings).toEqual({ url: 'https://vault.home.example', collection: 'family' });
    expect(home?.credentials).toBe(true);

    const moved = play({
      cmd: 'secretsource.update',
      ws: 'main',
      name: 'vault-home',
      settings: { url: 'https://vault.elsewhere.example' },
    });
    expect(moved.map((e) => e.type)).toEqual(['error']);
  });

  it('refuses an add and keeps nothing of it', () => {
    const events = play(
      {
        cmd: 'secretsource.add',
        ws: 'main',
        sourceType: 'bitwarden',
        name: 'vault-attic',
        settings: { url: 'https://vault.example', collection: 'nocturn' },
        credentials: { client_id: 'user.x', client_secret: 's', email: 'e@x', master_password: 'demo-master-pw' },
      },
      { cmd: 'secretsource.list', ws: 'main' },
    );
    expect(events.map((e) => e.type)).toEqual(['error', 'secretsource.list']);
    expect(JSON.stringify(events)).not.toContain('demo-master-pw');
  });
});
