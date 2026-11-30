/**
 * The approval side of the demo: the questions that wait, the inbox they wait in, the answers that
 * resume what was parked, and the devices asking to pair (`join.list`).
 *
 * The questions are the real daemon's shapes (`approval.request` with holder, tool, secret, args,
 * locked, expiresAt and options) and so is the inbox (`notification.list` of `InboxEntry`, read
 * state, `notification.changed`, `approval.history`; internal/serve/notification.go, approval.go,
 * internal/view/inbox.go). What the demo starts with, relative to now:
 *
 * - a chat, "Install Immich", parked on adding a DNS entry with a secret (once, for 2 h in this
 *   chat, always, and a wider grant under always);
 * - the agent `backup` waiting to write to the NAS, locked to ask (only once is offered);
 * - an iPad asking to pair;
 * - a run, a notice and two answers given earlier (a reminder that came due is the work domain's).
 *
 * As the real daemon does, every open question is presented again when a device comes to the
 * foreground (`presence.set active`), marked `again`, so the demo opens on the start page and not on
 * a sheet; the questions wait in the Inbox. Forty seconds after the first, `claude-desktop` asks to send a
 * mail; half a minute later another device answers it, so the app shows a question closing here
 * without being answered here.
 *
 * A chat turn started in the app parks on `chatApprovalRequest`, asked from the chat's script
 * (`data/chat.ts`); the turn's own `resume` says what it does next, so this file knows that a turn is
 * parked, never what it says. The live conversation's approval (`data/voice.ts`) is answered by that
 * domain, which the daemon asks first.
 */

import {
  DENY_OPTION,
  type ApprovalEntry,
  type ApprovalOption,
  type ApprovalRequest,
  type InboxEntry,
  type Join,
  type ServerEvent,
} from '../../protocol/nocturn-protocol';
import type { DemoChat, DemoContext, DemoDomain, Step, Turn } from '../demo-domain';

const SECOND = 1000;
const MINUTE = 60 * SECOND;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

const iso = (t: number): string => new Date(t).toISOString();

/** When the remote device's question arrives after the first foreground, and when another device
    answers it if this one has not. */
export const REMOTE_ASKS_AFTER = 40 * SECOND;
export const REMOTE_ANSWERED_AFTER = 30 * SECOND;

/** The chat parked on the DNS entry. */
export const IMMICH_CHAT = 'b7e1d2c3a4f5';
export const DNS_ASK = 'a0d15e000001';
export const BACKUP_ASK = 'a0b4c0000002';
export const REMOTE_ASK = 'a0c1d0000003';
export const IPAD_JOIN = 'jn0a1b2c3d4e';

/** The ids are the broker's own vocabulary (internal/hitl/broker.go). DENY_OPTION is never offered:
    the sheet answers with it to refuse, so nothing the daemon sends can approve. */
const CHAT_OPTIONS = (widen: string): ApprovalOption[] => [
  { id: 'once', recall: 'never' },
  { id: 'session', recall: 'timed', durationMs: 2 * HOUR },
  { id: 'always', recall: 'always' },
  { id: 'widen0', recall: 'always', widen: { kind: 'net', target: widen } },
];

/**
 * The question the scripted chat turn parks on: a write to a host the workspace has not granted,
 * with the token it would send. `frame` names the parked tool call by ITS id, which is what freezes
 * that frame's timer and paints the parked branch.
 */
export function chatApprovalRequest(chatId: string, approvalId: string, frame: number): ApprovalRequest {
  return {
    type: 'approval.request',
    id: approvalId,
    frame,
    chatId,
    holder: `chat:${chatId}`,
    tool: 'http_write',
    kind: 'net',
    target: 'api.github.com',
    secret: 'github-token',
    args: 'method=POST path=/repos/nocturn/nocturn/issues',
    expiresAt: new Date(Date.now() + 10 * MINUTE).toISOString(),
    options: CHAT_OPTIONS('*.github.com'),
  };
}

/** Anything the daemon did not offer refuses — the same rule the broker keeps (`pick()` in
    internal/hitl), so there is no value here that approves by accident. */
function chosen(req: ApprovalRequest, option: string): ApprovalOption | undefined {
  if (option === DENY_OPTION) return undefined;
  return req.options.find((o) => o.id === option);
}

/** How an answer ends an approval, as the inbox keeps it (hitl.Outcome). */
function outcomeOf(o: ApprovalOption | undefined): NonNullable<ApprovalEntry['detail']['outcome']> {
  if (!o) return 'denied';
  return o.recall === 'never' ? 'once' : o.recall;
}

/** The chat that waits on the DNS entry: its first message sent, its turn parked on the question. */
function immichChat(now: number): DemoChat {
  return {
    meta: {
      id: IMMICH_CHAT,
      name: 'Install Immich',
      source: 'user',
      created: iso(now - 3 * MINUTE),
      updated: iso(now - 1 * MINUTE),
      read: iso(now - 3 * MINUTE),
      turns: 0,
      preview: 'This is the rack. Put Immich on the box on the left and give it a DNS name.',
    },
    messages: [],
    tools: [],
  };
}

const IMMICH_INPUT = 'This is the rack. Put Immich on the box on the left and give it a DNS name.';
const IMMICH_TEXT =
  'Immich is up on the box on the left, at 192.168.1.42. The name goes on the firewall, which is a change there and not mine to make alone:';
const DNS_ARGS = JSON.stringify({ host: 'photos', domain: 'home.example', server: '192.168.1.42' });

function dnsAsk(now: number): ApprovalRequest {
  return {
    type: 'approval.request',
    id: DNS_ASK,
    frame: 1,
    chatId: IMMICH_CHAT,
    holder: `chat:${IMMICH_CHAT}`,
    tool: 'opnsense_unbound_add',
    kind: 'net',
    target: 'fw.home.example',
    secret: 'opnsense-api',
    args: 'host=photos.home.example → 192.168.1.42 description="Immich"',
    expiresAt: iso(now + HOUR),
    options: CHAT_OPTIONS('*.home.example'),
  };
}

function backupAsk(now: number): ApprovalRequest {
  return {
    type: 'approval.request',
    id: BACKUP_ASK,
    holder: 'agent:backup',
    tool: 'file_write',
    kind: 'file',
    target: '/mnt/nas/backups',
    args: 'name=photos-weekly.tar.zst size=4.2GB',
    locked: true,
    expiresAt: iso(now + HOUR),
    options: [{ id: 'once', recall: 'never' }],
  };
}

function remoteAsk(now: number): ApprovalRequest {
  return {
    type: 'approval.request',
    id: REMOTE_ASK,
    holder: 'remote:claude-desktop',
    tool: 'mail_send',
    kind: 'mail.send',
    target: 'anna@example.org',
    secret: 'mail-smtp',
    args: 'subject="Photos from Saturday" attachments=3',
    expiresAt: iso(now + 10 * MINUTE),
    options: [
      { id: 'once', recall: 'never' },
      { id: 'always', recall: 'always' },
    ],
  };
}

/** The turn the Immich chat is parked in, already streamed up to its question. */
function parkTurn(ctx: DemoContext, req: ApprovalRequest): Turn {
  const turn = ctx.beginTurn(IMMICH_CHAT, IMMICH_INPUT, req.id);
  const events: ServerEvent[] = [
    { type: 'chat.turnStart', chatId: IMMICH_CHAT, frame: 0 },
    { type: 'chat.token', chatId: IMMICH_CHAT, frame: 0, text: IMMICH_TEXT },
    {
      type: 'chat.tool',
      chatId: IMMICH_CHAT,
      phase: 'start',
      frame: 0,
      id: 1,
      tool: 'opnsense_unbound_add',
      args: DNS_ARGS,
    },
    req,
  ];
  turn.events.push(...events);
  turn.text = IMMICH_TEXT;
  turn.resume = (approved) => immichResume(approved);
  return turn;
}

function immichResume(approved: boolean): Step[] {
  const chatId = IMMICH_CHAT;
  const end: ServerEvent = approved
    ? {
        type: 'chat.tool',
        chatId,
        phase: 'end',
        frame: 0,
        id: 1,
        tool: 'opnsense_unbound_add',
        args: DNS_ARGS,
        result: JSON.stringify({ uuid: '5d1e…', status: 'saved' }),
        durationMs: 341,
      }
    : {
        type: 'chat.tool',
        chatId,
        phase: 'end',
        frame: 0,
        id: 1,
        tool: 'opnsense_unbound_add',
        args: DNS_ARGS,
        err: 'denied by the human',
        durationMs: 9,
      };
  const text = approved
    ? '\n\nDone: photos.home.example points at Immich. Open it once and make the first account, which becomes the admin.'
    : '\n\nLeft the firewall alone. Immich is reachable at http://192.168.1.42:2283 until it has a name.';
  return [
    { after: 300, event: end },
    { after: 200, event: { type: 'chat.token', chatId, frame: 0, text } },
    { after: 120, event: { type: 'chat.turnEnd', chatId, frame: 0, tokens: approved ? 912 : 840 } },
  ];
}

/** The devices asking to pair, with the code to read out to each. */
export function demoJoins(): Join[] {
  return [{ joinId: IPAD_JOIN, name: 'iPad', platform: 'ios', code: '204815' }];
}

/** One kept entry of the workspace's log, as the inbox lists it. */
interface Kept {
  item: InboxEntry;
  at: number;
}

/** What the log holds when the demo starts: answers given, a notice. */
function seedLog(now: number): Kept[] {
  return [
    {
      at: now - 2 * HOUR,
      item: {
        id: 'approval:k01',
        kind: 'approval',
        at: iso(now - 2 * HOUR),
        read: true,
        chatId: 'c1a2b3c4d5e6',
        detail: {
          holder: 'chat:c1a2b3c4d5e6',
          tool: 'http_write',
          kind: 'net',
          target: 'api.github.com',
          secret: 'github-token',
          args: 'method=POST path=/repos/nocturn/nocturn/releases',
          outcome: 'once',
        },
      },
    },
    {
      at: now - DAY - 3 * HOUR,
      item: {
        id: 'notify:k03',
        kind: 'notify',
        at: iso(now - DAY - 3 * HOUR),
        read: true,
        title: 'NAS almost full',
        message: '91 % used on /mnt/nas.',
      },
    },
    {
      at: now - DAY - 5 * HOUR,
      item: {
        id: 'approval:k04',
        kind: 'approval',
        at: iso(now - DAY - 5 * HOUR),
        read: true,
        detail: {
          holder: 'agent:inbox-triage',
          tool: 'mail_send',
          kind: 'mail.send',
          target: 'billing@example-host.com',
          outcome: 'denied',
        },
      },
    },
  ];
}

export function approvalsDomain(ctx: DemoContext): DemoDomain {
  const start = ctx.now();
  ctx.chats.push(immichChat(start));

  /** The questions that wait and belong to no chat turn, with when they were asked. */
  const waiting = new Map<string, { req: ApprovalRequest; at: number }>();
  const dns = dnsAsk(start);
  waiting.set(DNS_ASK, { req: dns, at: start - 1 * MINUTE });
  waiting.set(BACKUP_ASK, { req: backupAsk(start), at: start - 14 * MINUTE });
  parkTurn(ctx, dns);

  /** When a chat turn's question was first seen, for its age in the inbox. */
  const seenAt = new Map<string, number>();
  const log: Kept[] = seedLog(start);
  let kept = 0;
  let foreground = false;

  /** Every question that waits: the seeded ones, then the chat turns parked on theirs. */
  function open(): { req: ApprovalRequest; at: number }[] {
    const out = [...waiting.values()];
    for (const turn of ctx.turns.values()) {
      if (!turn.approvalId || waiting.has(turn.approvalId)) continue;
      const req = turn.events.find(
        (e): e is ApprovalRequest => e.type === 'approval.request' && e.id === turn.approvalId,
      );
      if (!req) continue;
      if (!seenAt.has(req.id)) seenAt.set(req.id, ctx.now());
      out.push({ req, at: seenAt.get(req.id)! });
    }
    return out;
  }

  function changed(): void {
    ctx.soon({ type: 'notification.changed', ws: ctx.ws });
  }

  /** Keep an ended question in the log, read when someone answered it (hitl.Record). */
  function keep(
    req: ApprovalRequest,
    outcome: NonNullable<ApprovalEntry['detail']['outcome']>,
    option?: ApprovalOption,
  ): void {
    const at = ctx.now();
    const answered = outcome !== 'expired' && outcome !== 'cancelled';
    log.unshift({
      at,
      item: {
        id: `approval:e${(++kept).toString(16).padStart(4, '0')}`,
        kind: 'approval',
        at: iso(at),
        read: answered,
        chatId: req.chatId,
        detail: {
          holder: req.holder,
          tool: req.tool,
          kind: req.kind,
          target: req.target,
          secret: req.secret,
          args: req.args,
          outcome,
          remembered: option?.widen?.target ?? (outcome === 'once' || outcome === 'denied' ? undefined : req.target),
        },
      },
    });
  }

  /** Answer a question: keep how it ended, resume what was parked on it, tell every device. */
  function resolve(approvalId: string, option: string): void {
    const entry = open().find((w) => w.req.id === approvalId);
    if (!entry) return;
    const o = chosen(entry.req, option);
    ctx.soon({ type: 'approval.resolved', id: approvalId });
    waiting.delete(approvalId);
    keep(entry.req, outcomeOf(o), o);
    changed();

    const parked = [...ctx.turns.entries()].find(([, t]) => t.approvalId === approvalId);
    if (!parked) return;
    const [chatId, turn] = parked;
    turn.approvalId = undefined;
    ctx.run(chatId, turn, turn.resume?.(!!o) ?? [], () => ctx.finish(chatId, turn));
  }

  /** The first foreground: a remote device asks a little later, and another device answers it. */
  function remoteLater(): void {
    ctx.schedule(REMOTE_ASKS_AFTER, () => {
      const req = remoteAsk(ctx.now());
      waiting.set(req.id, { req, at: ctx.now() });
      ctx.emit(req);
      ctx.emit({ type: 'notification.changed', ws: ctx.ws });
      ctx.schedule(REMOTE_ANSWERED_AFTER, () => {
        if (!waiting.has(req.id)) return;
        waiting.delete(req.id);
        keep(req, 'once', req.options[0]);
        ctx.emit({ type: 'approval.resolved', id: req.id });
        ctx.emit({ type: 'notification.changed', ws: ctx.ws });
      });
    });
  }

  /** The agents' finished runs, from the shared chat store: read when their chat is. */
  function runs(): Kept[] {
    return ctx.metasOf('agent').map((m) => ({
      at: Date.parse(m.updated),
      item: {
        id: `run:${m.id}`,
        kind: 'run',
        at: m.updated,
        read: !!m.read && m.read >= m.updated,
        title: m.name,
        message: m.preview,
        chatId: m.id,
        detail: { agent: m.agent ?? m.name, err: m.err },
      },
    }));
  }

  /** The inbox: what waits (newest first), then the rest (newest first). */
  function items(): InboxEntry[] {
    const asks: Kept[] = open().map(({ req, at }) => ({
      at,
      item: {
        id: `waiting:${req.id}`,
        kind: 'approval',
        at: iso(at),
        read: false,
        waiting: true,
        chatId: req.chatId,
        detail: {
          approvalId: req.id,
          holder: req.holder,
          tool: req.tool,
          kind: req.kind,
          target: req.target,
          secret: req.secret,
          args: req.args,
          expiresAt: req.expiresAt,
        },
      },
    }));
    const pairing: InboxEntry[] = demoJoins().map((j) => ({
      id: `pairing:${j.joinId}`,
      kind: 'pairing',
      read: false,
      waiting: true,
      title: j.name,
      detail: { joinId: j.joinId, platform: j.platform },
    }));
    const newest = (a: Kept, b: Kept) => b.at - a.at;
    // The other sources (work items): what waits on the owner below the questions, the rest by time.
    const others = ctx.inbox.flatMap((s) => s.items());
    const theirs = (waiting: boolean): Kept[] =>
      others.filter((i) => !!i.waiting === waiting).map((item) => ({ at: item.at ? Date.parse(item.at) : 0, item }));
    return [
      ...asks.sort(newest).map((k) => k.item),
      ...pairing,
      ...theirs(true)
        .sort(newest)
        .map((k) => k.item),
      ...[...log, ...runs(), ...theirs(false)].sort(newest).map((k) => k.item),
    ];
  }

  function markRead(ids: readonly string[] | undefined): void {
    let n = 0;
    for (const k of log) {
      if (!k.item.read && (!ids || ids.includes(k.item.id))) {
        k.item = { ...k.item, read: true };
        n++;
      }
    }
    for (const chat of ctx.chats) {
      const m = chat.meta;
      if (m.source !== 'agent' || (ids && !ids.includes(`run:${m.id}`))) continue;
      if (m.read && m.read >= m.updated) continue;
      chat.meta = { ...m, read: m.updated };
      ctx.soon({ type: 'chat.activity', ws: ctx.ws, chat: chat.meta });
      n++;
    }
    for (const s of ctx.inbox) n += s.markRead(ids);
    if (n) changed();
  }

  return {
    handle(cmd) {
      switch (cmd.cmd) {
        case 'approval.resolve':
          resolve(cmd.id, cmd.option);
          return true;
        case 'presence.set':
          // A device in the foreground is shown every open question again (hitl's re-present).
          if (cmd.active) {
            for (const { req } of open()) ctx.soon({ ...req, again: true });
            if (!foreground) remoteLater();
            foreground = true;
          }
          return false; // the settings domain keeps presence too
        case 'join.list':
          ctx.soon({ type: 'join.list', joins: demoJoins() });
          return true;
        case 'notification.list': {
          const all = items();
          ctx.soon({ type: 'notification.list', ws: cmd.ws, items: all, unread: all.filter((i) => !i.read).length });
          return true;
        }
        case 'notification.markRead':
          markRead(cmd.all ? undefined : (cmd.ids ?? []));
          return true;
        case 'approval.history':
          ctx.soon({
            type: 'approval.history',
            ws: cmd.ws,
            // The ended ones: what waits is the broker's, not the log's (inboxApprovals in serve).
            items: items().filter((i): i is ApprovalEntry => i.kind === 'approval' && !i.waiting),
          });
          return true;
      }
      return false;
    },
  };
}
