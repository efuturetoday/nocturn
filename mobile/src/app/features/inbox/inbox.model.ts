import type { InboxEntry, Join, Widget } from '../../core/protocol/nocturn-protocol';
import { groupCode } from '../../shared/pairing-code';
import type { Ask, ClosedElsewhere } from '../../core/services/approval.service';
import {
  actionLine,
  answered,
  holderLabel,
  outcomeKind,
  outcomeWords,
  questionLine,
  type ChatName,
} from '../approvals/words';

/**
 * The Inbox as rows (mock 08), a pure function of what the daemon listed (`notification.list`), the
 * questions this device holds (ApprovalService), the join codes (`join.list`), the watches whose
 * request waits (`widget.list`) and the clock. The page only draws what comes out of here.
 */

/** Where tapping a row leads. */
export type RowAction =
  | { kind: 'review'; approvalId: string }
  | { kind: 'chat'; chatId: string }
  | { kind: 'run'; chatId: string }
  | { kind: 'work'; itemId: string }
  | { kind: 'watch'; name: string }
  | { kind: 'none' };

export interface InboxRow {
  key: string;
  /** The inbox ids marking this row read names; none for a row this device made up. */
  ids: string[];
  /** The kind column: appr, pair, run, rem, note, once, deny … */
  kind: string;
  name: string;
  /** The name is an identifier (a tool and its target), set in Mono. */
  mono: boolean;
  sub: string;
  unread: boolean;
  /** A device's pairing code, in two groups of three ("204 815"). */
  code?: string;
  /** Ends in an amber REVIEW key. */
  review: boolean;
  action: RowAction;
}

export interface InboxSection {
  label: string;
  rows: InboxRow[];
  /** Has rows that can be marked read: the section offers "Mark read". */
  markable: boolean;
}

/** What the rows are made from. */
export interface InboxInput {
  items: readonly InboxEntry[];
  pending: readonly Ask[];
  joins: readonly Join[];
  closedElsewhere: readonly ClosedElsewhere[];
  /** The watches whose request waits for the owner (`WidgetService.pendingWatches`). */
  watches: readonly Widget[];
  /** A work item's title by id, for the item a watch follows; undefined when it is not listed. */
  itemTitle?: (id: string) => string | undefined;
  chats: ChatName;
  now: number;
}

const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

/** "now", "1 min ago", "3 h ago", "yesterday", "4 d ago". */
export function ago(at: number, now: number): string {
  const d = Math.max(0, now - at);
  if (d < MINUTE) return 'now';
  if (d < HOUR) return `${Math.floor(d / MINUTE)} min ago`;
  if (d < DAY) return `${Math.floor(d / HOUR)} h ago`;
  const days = dayIndex(at, now);
  return days <= 1 ? 'yesterday' : `${days} d ago`;
}

/** A time of day ("07:02") for today and yesterday, a date ("28 Nov") before that. */
export function when(at: number, now: number): string {
  if (dayIndex(at, now) <= 1) {
    const t = new Date(at);
    return `${pad(t.getHours())}:${pad(t.getMinutes())}`;
  }
  return new Date(at).toLocaleDateString('en-GB', { day: 'numeric', month: 'short' });
}

/** How many calendar days before `now` the time `at` lies (0 = today), in local time. */
export function dayIndex(at: number, now: number): number {
  const a = new Date(at);
  const n = new Date(now);
  const start = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
  return Math.round((start(n) - start(a)) / DAY);
}

function pad(n: number): string {
  return n < 10 ? `0${n}` : `${n}`;
}

function time(it: { at?: string }): number {
  const t = it.at ? Date.parse(it.at) : NaN;
  return Number.isNaN(t) ? 0 : t;
}

/** The waiting questions: the ones this device holds (it can answer them), and any the inbox lists
    that it does not hold (another device's to answer). Newest first, as the daemon lists them. */
export function waitingApprovals(input: InboxInput): InboxRow[] {
  const listed = new Map<string, InboxEntry>();
  for (const it of input.items) {
    if (it.kind === 'approval' && it.waiting && it.detail.approvalId) listed.set(it.detail.approvalId, it);
  }
  const rows: { at: number; row: InboxRow }[] = input.pending.map((a) => {
    const item = listed.get(a.id);
    const at = item ? time(item) || a.at : a.at;
    return {
      at,
      row: {
        key: `ask:${a.id}`,
        ids: [],
        kind: 'appr',
        name: questionLine(a),
        mono: false,
        sub: `${holderLabel(a.holder, a.chatId, input.chats)} · ${ago(at, input.now)}`,
        unread: true,
        review: true,
        action: { kind: 'review', approvalId: a.id },
      },
    };
  });
  for (const [id, it] of listed) {
    if (it.kind !== 'approval' || input.pending.some((a) => a.id === id)) continue;
    const d = it.detail;
    const at = time(it);
    rows.push({
      at,
      row: {
        key: `ask:${id}`,
        ids: [],
        kind: 'appr',
        name: questionLine(d),
        mono: false,
        sub: `${holderLabel(d.holder, it.chatId, input.chats)} · ${ago(at, input.now)}`,
        unread: true,
        review: false,
        action: { kind: 'none' },
      },
    });
  }
  return rows.sort((a, b) => b.at - a.at).map((r) => r.row);
}

/** The work items that wait on the owner: a draft to review, a question. They open in Work. */
export function waitingWork(input: InboxInput): InboxRow[] {
  return input.items
    .filter((it) => it.kind === 'work' && it.waiting)
    .sort((a, b) => time(b) - time(a))
    .map((it) => {
      const d = it.kind === 'work' ? it.detail : undefined;
      const draft = d?.type === 'draft';
      return {
        key: it.id,
        ids: [],
        kind: draft ? 'draft' : 'ask',
        name: draft && d?.tool ? (d.target ? `${d.tool} → ${d.target}` : d.tool) : it.title || 'A question',
        mono: draft,
        sub: `${draft ? 'Draft to review' : 'Question for you'} · ${ago(time(it), input.now)}`,
        unread: true,
        review: true,
        action: d ? { kind: 'work', itemId: d.itemId } : { kind: 'none' },
      } satisfies InboxRow;
    });
}

/**
 * The watches the assistant made whose request waits for the owner. Until it is accepted a watch
 * never runs, and nothing else asks: the daemon lists no inbox entry for it. Each opens the request
 * sheet (REVIEW), where it is accepted or rejected.
 */
export function waitingWatches(input: InboxInput): InboxRow[] {
  return input.watches.map((w) => {
    const item = w.item ? input.itemTitle?.(w.item) : undefined;
    return {
      key: `watch:${w.name}`,
      ids: [],
      kind: 'watch',
      name: w.title || w.name,
      mono: !w.title,
      sub: item ? `Watch to accept · follows ${item}` : 'Watch to accept · what it calls and does',
      unread: true,
      review: true,
      action: { kind: 'watch', name: w.name },
    } satisfies InboxRow;
  });
}

/** The devices asking to join, with the code to read out to them. */
export function pairings(input: InboxInput): InboxRow[] {
  const rows: InboxRow[] = [];
  const seen = new Set<string>();
  for (const it of input.items) {
    if (it.kind !== 'pairing') continue;
    const join = input.joins.find((j) => j.joinId === it.detail.joinId);
    seen.add(it.detail.joinId);
    rows.push(pairingRow(it.detail.joinId, it.title || join?.name || 'A device', join?.code));
  }
  for (const j of input.joins) if (!seen.has(j.joinId)) rows.push(pairingRow(j.joinId, j.name, j.code));
  return rows;
}

function pairingRow(joinId: string, name: string, code: string | undefined): InboxRow {
  return {
    key: `pair:${joinId}`,
    ids: [],
    kind: 'pair',
    name: `${name} wants to pair`,
    mono: false,
    sub: code ? 'Show it this code' : 'Its code is on the way',
    unread: true,
    code: code ? groupCode(code) : undefined,
    review: false,
    action: { kind: 'none' },
  };
}

/** One row for an item that does not wait. */
export function pastRow(it: InboxEntry, input: InboxInput, elsewhere: boolean): InboxRow {
  const at = time(it);
  const clock = at ? when(at, input.now) : '';
  const base = { key: it.id, ids: [it.id], unread: !it.read, review: false, mono: false };
  const tail = (s: string) => [s, clock].filter(Boolean).join(' · ');
  switch (it.kind) {
    case 'approval': {
      const d = it.detail;
      const how = outcomeWords(d) + (elsewhere && answered(d.outcome) ? ' on another device' : '');
      return {
        ...base,
        kind: outcomeKind(d.outcome),
        name: actionLine(d),
        mono: true,
        sub: tail(`${how} · ${holderLabel(d.holder, it.chatId, input.chats)}`),
        action: it.chatId ? { kind: 'chat', chatId: it.chatId } : { kind: 'none' },
      };
    }
    case 'run': {
      const agent = it.detail.agent || it.title || 'An agent';
      return {
        ...base,
        kind: 'run',
        name: `${agent} ${it.detail.err ? 'failed' : 'finished'}`,
        sub: tail(it.detail.err || it.message || ''),
        action: it.chatId ? { kind: 'run', chatId: it.chatId } : { kind: 'none' },
      };
    }
    case 'remind':
      return {
        ...base,
        kind: 'rem',
        name: it.title || it.message || 'Reminder',
        sub: tail(it.title && it.message ? it.message : 'Reminder'),
        action: { kind: 'work', itemId: it.detail.itemId },
      };
    case 'work':
      return {
        ...base,
        kind: it.detail.type === 'draft' ? 'draft' : 'ask',
        name: it.title || 'A work item',
        sub: tail('Work'),
        action: { kind: 'work', itemId: it.detail.itemId },
      };
    case 'notify':
      return {
        ...base,
        kind: 'note',
        name: it.title || it.message || 'Notice',
        sub: tail(it.title ? it.message || 'Notice' : 'Notice'),
        action: it.chatId ? { kind: 'chat', chatId: it.chatId } : { kind: 'none' },
      };
    case 'pairing':
      return { ...pairingRow(it.detail.joinId, it.title || 'A device', undefined), ids: [it.id] };
  }
}

/**
 * Which ended approvals in the list closed while this device held them unanswered, and which of
 * those closes the list does not show yet (the daemon keeps the record a moment after it says the
 * question closed). An ended item carries no approval id, so the two are matched by what was asked.
 */
export function matchElsewhere(input: InboxInput): { matched: Set<string>; unmatched: ClosedElsewhere[] } {
  const matched = new Set<string>();
  const unmatched: ClosedElsewhere[] = [];
  for (const c of input.closedElsewhere) {
    const hit = input.items.find(
      (it) =>
        it.kind === 'approval' &&
        !it.waiting &&
        !matched.has(it.id) &&
        it.detail.kind === c.ask.kind &&
        (it.detail.target ?? '') === (c.ask.target ?? '') &&
        (it.detail.tool ?? '') === (c.ask.tool ?? '') &&
        time(it) >= c.ask.at - MINUTE,
    );
    if (hit) matched.add(hit.id);
    else unmatched.push(c);
  }
  return { matched, unmatched };
}

function elsewhereRow(c: ClosedElsewhere, input: InboxInput): InboxRow {
  const a = c.ask;
  const lapsed = a.expiresAt ? Date.parse(a.expiresAt) <= c.at : false;
  return {
    key: `gone:${a.id}`,
    ids: [],
    kind: 'gone',
    name: actionLine(a),
    mono: true,
    sub: `${lapsed ? 'No answer in time' : 'Closed on another device'} · ${holderLabel(a.holder, a.chatId, input.chats)} · ${when(c.at, input.now)}`,
    unread: false,
    review: false,
    action: a.chatId ? { kind: 'chat', chatId: a.chatId } : { kind: 'none' },
  };
}

/** Rows of what does not wait, newest first, with this session's closes the list has not caught up on. */
function past(input: InboxInput, only: (it: InboxEntry) => boolean): { at: number; row: InboxRow }[] {
  const { matched, unmatched } = matchElsewhere(input);
  const rows = input.items
    .filter((it) => !it.waiting && only(it))
    .map((it) => ({ at: time(it), row: pastRow(it, input, matched.has(it.id)) }));
  for (const c of unmatched) rows.push({ at: c.at, row: elsewhereRow(c, input) });
  return rows.sort((a, b) => b.at - a.at);
}

/** Group dated rows under day heads, newest day first. */
function byDay(rows: { at: number; row: InboxRow }[], now: number, today: string): InboxSection[] {
  const out: InboxSection[] = [];
  for (const { at, row } of rows) {
    const d = at ? dayIndex(at, now) : 2;
    const label = d <= 0 ? today : d === 1 ? 'Yesterday' : 'Earlier';
    let s = out.find((x) => x.label === label);
    if (!s) {
      s = { label, rows: [], markable: false };
      out.push(s);
    }
    s.rows.push(row);
    if (row.unread && row.ids.length) s.markable = true;
  }
  return out;
}

/**
 * The Waiting segment: what needs an answer, the devices asking to pair, then what is new since the
 * owner last looked (unread, by day: "Earlier today").
 */
export function waitingSections(input: InboxInput): InboxSection[] {
  const out: InboxSection[] = [];
  const asks = [...waitingWork(input), ...waitingApprovals(input), ...waitingWatches(input)];
  if (asks.length) out.push({ label: 'Needs an answer', rows: asks, markable: false });
  const pairs = pairings(input);
  if (pairs.length) out.push({ label: 'New device', rows: pairs, markable: false });
  const fresh = past({ ...input, closedElsewhere: [] }, (it) => !it.read);
  out.push(...byDay(fresh, input.now, 'Earlier today'));
  return out;
}

/** The Recent segment: everything that does not wait, by day. */
export function recentSections(input: InboxInput): InboxSection[] {
  return byDay(
    past(input, () => true),
    input.now,
    'Today',
  );
}

/** How many questions wait for an answer: the Waiting tab's count (mock 08), a watch to accept
    among them. A device asking to pair waits too, and the drawer's unread count has it; the tab
    counts what asks for a decision. */
export function waitingCount(input: InboxInput): number {
  return waitingApprovals(input).length + waitingWork(input).length + input.watches.length;
}
