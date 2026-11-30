import { describe, it, expect } from 'vitest';
import {
  DENY_OPTION,
  type ApprovalRequest,
  type ClientCommand,
  type NotificationList,
  type ServerEvent,
} from '../../protocol/nocturn-protocol';
import { DemoDaemon, type DemoHost } from '../demo-daemon';
import { BACKUP_ASK, DNS_ASK, IMMICH_CHAT, REMOTE_ANSWERED_AFTER, REMOTE_ASK, REMOTE_ASKS_AFTER } from './approvals';

const WS = 'main';
const NOW = Date.UTC(2026, 10, 29, 9, 41);

/** A virtual clock: callbacks run in time order up to a horizon. */
class Host implements DemoHost {
  readonly events: ServerEvent[] = [];
  private clock = 0;
  private order = 0;
  private queue: { at: number; seq: number; fn: () => void }[] = [];
  now(): number {
    return NOW + this.clock;
  }
  emit(event: ServerEvent): void {
    this.events.push(event);
  }
  schedule(delayMs: number, fn: () => void): void {
    this.queue.push({ at: this.clock + delayMs, seq: this.order++, fn });
  }
  run(ms: number): void {
    const horizon = this.clock + ms;
    for (;;) {
      this.queue.sort((a, b) => a.at - b.at || a.seq - b.seq);
      if (!this.queue.length || this.queue[0].at > horizon) break;
      const next = this.queue.shift()!;
      this.clock = next.at;
      next.fn();
    }
    this.clock = horizon;
  }
  take(): ServerEvent[] {
    return this.events.splice(0);
  }
}

function daemon(): { host: Host; d: DemoDaemon; send: (...c: ClientCommand[]) => ServerEvent[] } {
  const host = new Host();
  const d = new DemoDaemon(host);
  return {
    host,
    d,
    send: (...cmds) => {
      for (const c of cmds) d.handle(c);
      host.run(1);
      return host.take();
    },
  };
}

const asks = (events: ServerEvent[]) => events.filter((e): e is ApprovalRequest => e.type === 'approval.request');
const inbox = (events: ServerEvent[]) => events.find((e): e is NotificationList => e.type === 'notification.list')!;

describe('the demo’s questions', () => {
  it('presents every open question when a device comes to the foreground', () => {
    const { send } = daemon();
    const shown = asks(send({ cmd: 'presence.set', active: true }));
    expect(shown.map((a) => a.id)).toEqual([DNS_ASK, BACKUP_ASK]);
  });

  it('asks as the real daemon does: holder, tool, target, secret, args, lock and expiry', () => {
    const { send } = daemon();
    const [dns, backup] = asks(send({ cmd: 'presence.set', active: true }));
    expect(dns).toMatchObject({
      holder: `chat:${IMMICH_CHAT}`,
      chatId: IMMICH_CHAT,
      tool: 'opnsense_unbound_add',
      target: 'fw.home.example',
      secret: 'opnsense-api',
    });
    expect(dns.args).toBeTruthy();
    expect(dns.options.map((o) => o.recall)).toEqual(['never', 'timed', 'always', 'always']);
    expect(dns.options.find((o) => o.recall === 'timed')!.durationMs).toBe(2 * 3600_000);
    expect(backup).toMatchObject({ holder: 'agent:backup', locked: true });
    expect(backup.secret).toBeUndefined();
    expect(backup.options).toEqual([{ id: 'once', recall: 'never' }]);
    for (const a of [dns, backup]) expect(Date.parse(a.expiresAt)).toBeGreaterThan(NOW);
  });

  it('hands over the parked chat with its question, and resumes it on an answer', () => {
    const { send, host } = daemon();
    const [snap] = send({ cmd: 'chat.open', ws: WS, kind: 'user', id: IMMICH_CHAT }).filter(
      (e) => e.type === 'chat.snapshot',
    );
    expect(snap).toMatchObject({ inflightRunning: true });
    const handed = snap.type === 'chat.snapshot' ? (snap.inflightEvents ?? []) : [];
    expect(handed.some((e) => e.type === 'approval.request' && e.id === DNS_ASK)).toBe(true);

    send({ cmd: 'approval.resolve', id: DNS_ASK, option: 'session' });
    host.run(5000);
    const after = host.take();
    expect(after.some((e) => e.type === 'chat.turnEnd' && e.chatId === IMMICH_CHAT)).toBe(true);
  });

  it('answers two questions one after the other, each closing and kept as answered', () => {
    const { send } = daemon();
    send({ cmd: 'presence.set', active: true });
    const first = send({ cmd: 'approval.resolve', id: BACKUP_ASK, option: 'once' });
    expect(first).toContainEqual({ type: 'approval.resolved', id: BACKUP_ASK });
    expect(first.some((e) => e.type === 'notification.changed')).toBe(true);
    const second = send({ cmd: 'approval.resolve', id: DNS_ASK, option: DENY_OPTION });
    expect(second).toContainEqual({ type: 'approval.resolved', id: DNS_ASK });

    const list = inbox(send({ cmd: 'notification.list', ws: WS }));
    expect(list.items.filter((i) => i.kind === 'approval' && i.waiting)).toEqual([]);
    const ended = list.items.filter((i) => i.kind === 'approval' && !i.waiting);
    const outcomes = ended.map((i) => (i.kind === 'approval' ? i.detail.outcome : null));
    expect(outcomes.slice(0, 2)).toEqual(['denied', 'once']);
    expect(ended.slice(0, 2).every((i) => i.read)).toBe(true);
  });

  it('refuses an option it never offered', () => {
    const { send } = daemon();
    send({ cmd: 'approval.resolve', id: BACKUP_ASK, option: 'always' });
    const list = inbox(send({ cmd: 'notification.list', ws: WS }));
    const [last] = list.items.filter((i) => i.kind === 'approval' && !i.waiting);
    expect(last.kind === 'approval' && last.detail.outcome).toBe('denied');
  });

  it('a remote device asks later, and another device answers it', () => {
    const { send, host } = daemon();
    send({ cmd: 'presence.set', active: true });
    host.run(REMOTE_ASKS_AFTER);
    expect(asks(host.take()).map((a) => a.id)).toEqual([REMOTE_ASK]);
    host.run(REMOTE_ANSWERED_AFTER);
    const closed = host.take();
    expect(closed).toContainEqual({ type: 'approval.resolved', id: REMOTE_ASK });
    expect(closed.some((e) => e.type === 'notification.changed')).toBe(true);
  });
});

describe('the demo’s inbox', () => {
  it('lists what waits on top, then the rest newest first, with the unread count', () => {
    const { send } = daemon();
    const list = inbox(send({ cmd: 'notification.list', ws: WS }));
    const waiting = list.items.filter((i) => i.waiting);
    expect(waiting.map((i) => i.kind)).toEqual(['approval', 'approval', 'pairing', 'work', 'work', 'work']);
    expect(list.items.slice(0, waiting.length)).toEqual(waiting);
    const rest = list.items.filter((i) => !i.waiting);
    const times = rest.map((i) => Date.parse(i.at!));
    expect([...times].sort((a, b) => b - a)).toEqual(times);
    expect(new Set(rest.map((i) => i.kind))).toEqual(new Set(['approval', 'remind', 'notify', 'run']));
    expect(list.unread).toBe(list.items.filter((i) => !i.read).length);
  });

  it('answers a waiting question by the approval id in its detail', () => {
    const { send } = daemon();
    const list = inbox(send({ cmd: 'notification.list', ws: WS }));
    const ids = list.items.flatMap((i) => (i.kind === 'approval' && i.waiting ? [i.detail.approvalId] : []));
    expect(ids).toEqual(expect.arrayContaining([DNS_ASK, BACKUP_ASK]));
    const pairing = list.items.find((i) => i.kind === 'pairing');
    expect(pairing?.kind === 'pairing' && pairing.detail.joinId).toBeTruthy();
  });

  it('marks read by id, or all, and never what waits', () => {
    const { send } = daemon();
    const before = inbox(send({ cmd: 'notification.list', ws: WS }));
    const unread = before.items.filter((i) => !i.read && !i.waiting);
    expect(unread.length).toBeGreaterThan(0);

    const marked = send({ cmd: 'notification.markRead', ws: WS, ids: [unread[0].id] });
    expect(marked.some((e) => e.type === 'notification.changed')).toBe(true);
    const one = inbox(send({ cmd: 'notification.list', ws: WS }));
    expect(one.unread).toBe(before.unread - 1);

    send({ cmd: 'notification.markRead', ws: WS, all: true });
    const all = inbox(send({ cmd: 'notification.list', ws: WS }));
    expect(all.items.filter((i) => !i.read).every((i) => i.waiting)).toBe(true);
    expect(all.unread).toBe(all.items.filter((i) => i.waiting).length);
  });

  it('answers approval.history with the approvals alone', () => {
    const { send } = daemon();
    const [h] = send({ cmd: 'approval.history', ws: WS }).filter((e) => e.type === 'approval.history');
    expect(
      h.type === 'approval.history' && h.items.length > 0 && h.items.every((i) => i.kind === 'approval' && !i.waiting),
    ).toBe(true);
  });
});
