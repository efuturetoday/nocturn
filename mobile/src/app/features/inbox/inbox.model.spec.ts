import { describe, expect, it } from 'vitest';
import { groupCode } from '../../shared/pairing-code';
import type { InboxEntry, Widget } from '../../core/protocol/nocturn-protocol';
import type { Ask } from '../../core/services/approval.service';
import type { ChatName } from '../approvals/words';
import {
  ago,
  matchElsewhere,
  recentSections,
  waitingCount,
  waitingSections,
  when,
  type InboxInput,
} from './inbox.model';

const NOW = new Date(2026, 10, 29, 9, 41).getTime();
const MIN = 60_000;
const iso = (t: number) => new Date(t).toISOString();
const chats: ChatName = (id) => (id === 'c1' ? { name: 'Install Immich' } : undefined);

const DNS: Ask = {
  id: 'a1',
  chatId: 'c1',
  holder: 'chat:c1',
  tool: 'opnsense_unbound_add',
  kind: 'net',
  target: 'fw.home.example',
  options: [{ id: 'once', recall: 'never' }],
  at: NOW - 30_000,
};
const BACKUP: Ask = {
  id: 'a2',
  holder: 'agent:backup',
  tool: 'file_write',
  kind: 'file',
  target: '/mnt/nas/backups',
  options: [{ id: 'once', recall: 'never' }],
  at: NOW - 10_000,
};

const ITEMS: InboxEntry[] = [
  {
    id: 'waiting:a1',
    kind: 'approval',
    at: iso(NOW - 1 * MIN),
    read: false,
    waiting: true,
    chatId: 'c1',
    detail: {
      approvalId: 'a1',
      holder: 'chat:c1',
      tool: 'opnsense_unbound_add',
      kind: 'net',
      target: 'fw.home.example',
    },
  },
  {
    id: 'waiting:a2',
    kind: 'approval',
    at: iso(NOW - 14 * MIN),
    read: false,
    waiting: true,
    detail: { approvalId: 'a2', holder: 'agent:backup', tool: 'file_write', kind: 'file', target: '/mnt/nas/backups' },
  },
  { id: 'pairing:j1', kind: 'pairing', read: false, waiting: true, title: 'iPad', detail: { joinId: 'j1' } },
  {
    id: 'run:r1',
    kind: 'run',
    at: iso(NOW - 159 * MIN),
    read: false,
    chatId: 'r1',
    title: 'morning-briefing',
    message: 'Three items, nothing needing you',
    detail: { agent: 'morning-briefing' },
  },
  {
    id: 'remind:m1',
    kind: 'remind',
    at: iso(NOW - 41 * MIN),
    read: true,
    title: 'Call the dentist back',
    message: '',
    detail: { itemId: 'w-m1', type: 'task' },
  },
  {
    id: 'approval:e1',
    kind: 'approval',
    at: iso(NOW - 87 * MIN),
    read: true,
    chatId: 'c9',
    detail: { holder: 'chat:c9', tool: 'http_write', kind: 'net', target: 'api.github.com', outcome: 'once' },
  },
];

function input(more: Partial<InboxInput> = {}): InboxInput {
  return {
    items: ITEMS,
    pending: [DNS, BACKUP],
    joins: [{ joinId: 'j1', name: 'iPad', code: '204815' }],
    closedElsewhere: [],
    watches: [],
    chats,
    now: NOW,
    ...more,
  };
}

describe('the Inbox, Waiting', () => {
  it('needs an answer, then the new device with its code, then what is new today', () => {
    const s = waitingSections(input());
    expect(s.map((x) => x.label)).toEqual(['Needs an answer', 'New device', 'Earlier today']);
    const [asks, pair, fresh] = s;
    expect(asks.rows.map((r) => [r.kind, r.name, r.sub, r.review])).toEqual([
      ['appr', 'Add a DNS entry on fw.home.example', 'Chat · Install Immich · 1 min ago', true],
      ['appr', 'Write to /mnt/nas/backups', 'Agent · backup · 14 min ago', true],
    ]);
    expect(pair.rows[0]).toMatchObject({ kind: 'pair', name: 'iPad wants to pair', code: '204 815' });
    expect(fresh.rows.map((r) => r.name)).toEqual(['morning-briefing finished']);
    expect(fresh.markable).toBe(true);
    expect(waitingCount(input())).toBe(2);
  });

  it('a question this device does not hold is listed without REVIEW', () => {
    const rows = waitingSections(input({ pending: [DNS] }))[0].rows;
    expect(rows.find((r) => r.name.startsWith('Write'))!.review).toBe(false);
  });

  it('shows what this device holds before the list arrives', () => {
    const s = waitingSections(input({ items: [], joins: [] }));
    expect(s.map((x) => x.label)).toEqual(['Needs an answer']);
    expect(s[0].rows).toHaveLength(2);
  });
});

describe('the Inbox, a watch to accept', () => {
  const PICKUP: Widget = {
    name: 'parcel-pickup',
    title: 'Parcel ready for pickup',
    kind: 'watch',
    status: 'pending',
    item: 'w-parcel',
    spec: {},
  };

  it('waits among what needs an answer, with REVIEW, and counts', () => {
    const titles = (id: string) => (id === 'w-parcel' ? 'Pick up the parcel' : undefined);
    const s = waitingSections(input({ watches: [PICKUP], itemTitle: titles }));
    const row = s[0].rows.find((r) => r.kind === 'watch');
    expect(row).toMatchObject({
      name: 'Parcel ready for pickup',
      sub: 'Watch to accept · follows Pick up the parcel',
      review: true,
      action: { kind: 'watch', name: 'parcel-pickup' },
    });
    expect(waitingCount(input({ watches: [PICKUP] }))).toBe(3);
  });

  it('is the only thing that waits when nothing else does', () => {
    const s = waitingSections(input({ items: [], pending: [], joins: [], watches: [PICKUP] }));
    expect(s.map((x) => x.label)).toEqual(['Needs an answer']);
    expect(s[0].rows.map((r) => r.key)).toEqual(['watch:parcel-pickup']);
  });
});

describe('the Inbox, Recent', () => {
  it('lists what does not wait, newest first by day, with what each answer was', () => {
    const [today] = recentSections(input());
    expect(today.label).toBe('Today');
    expect(today.rows.map((r) => [r.kind, r.name])).toEqual([
      ['rem', 'Call the dentist back'],
      ['once', 'http_write api.github.com'],
      ['run', 'morning-briefing finished'],
    ]);
    expect(today.rows[1].sub).toMatch(/^Allowed once · Chat · \d\d:\d\d$/);
    expect(today.rows[1].mono).toBe(true);
  });

  it('a question that closed here unanswered says another device answered it', () => {
    const ended: InboxEntry = {
      id: 'approval:e2',
      kind: 'approval',
      at: iso(NOW),
      read: true,
      detail: { holder: 'agent:backup', tool: 'file_write', kind: 'file', target: '/mnt/nas/backups', outcome: 'once' },
    };
    const closed = [{ ask: BACKUP, at: NOW }];
    // Before the daemon has kept it: a line of this device's own.
    const before = recentSections(input({ closedElsewhere: closed }))[0].rows[0];
    expect(before).toMatchObject({ kind: 'gone', name: 'file_write /mnt/nas/backups' });
    expect(before.sub).toContain('Closed on another device');
    // Once listed: the kept entry, worded as answered elsewhere, and no second line.
    const after = input({ items: [...ITEMS, ended], closedElsewhere: closed });
    expect(matchElsewhere(after).matched.has('approval:e2')).toBe(true);
    const rows = recentSections(after)[0].rows;
    expect(rows.filter((r) => r.name === 'file_write /mnt/nas/backups')).toHaveLength(1);
    expect(rows[0].sub).toContain('Allowed once on another device');
  });
});

describe('the words of time', () => {
  it('says ages and clock times', () => {
    expect(ago(NOW - 20_000, NOW)).toBe('now');
    expect(ago(NOW - 14 * MIN, NOW)).toBe('14 min ago');
    expect(ago(NOW - 3 * 60 * MIN, NOW)).toBe('3 h ago');
    expect(when(new Date(2026, 10, 29, 7, 2).getTime(), NOW)).toBe('07:02');
    expect(groupCode('204815')).toBe('204 815');
  });
});
