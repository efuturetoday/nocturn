import type { Widget, WorkItem, WorkType } from '../../core/protocol/nocturn-protocol';
import { waitsOnOwner } from '../../core/services/work.service';
import { clock, dayWord, dueIn } from '../../shared/time/words';
import { factsOf } from './blocks/facts-block';
import { imagesOf, isImage } from './blocks/images-block';

/**
 * Work items as the pages draw them: pure functions of what the daemon listed and the clock. The
 * blocks (blocks/, each with the helpers that read its part of an item) read an item's data only
 * through `lookup` and `stringsAt` (blocks/data.ts), so any type the registry has is drawn from its
 * layout and nothing here knows a type by name.
 */

/** The card of an item in a cards view: its first image, title and facts. */
export function cardOf(item: WorkItem, type: WorkType | undefined): { image?: string; facts: string[] } {
  const imgBlock = type?.layout.find((b) => b.block === 'images');
  const image = imgBlock ? imagesOf(item, imgBlock)[0]?.ref : item.attachments.find(isImage)?.ref;
  const factBlock = type?.layout.find((b) => b.block === 'facts');
  return { image, facts: factBlock ? factsOf(item, factBlock).map((f) => f.value) : [] };
}

/** The tabs of the All view. */
export type WorkTab = 'waiting' | 'open' | 'upcoming' | 'done';

/** The tab of the All view a name is, or undefined for none (a query parameter that is not one). */
export function tabOf(name: string | null | undefined): WorkTab | undefined {
  return name === 'waiting' || name === 'open' || name === 'upcoming' || name === 'done' ? name : undefined;
}

/** Whether an item has ended: done or dropped. */
export function isClosed(it: WorkItem): boolean {
  return it.status === 'done' || it.status === 'dropped';
}

/**
 * The items of one tab. Open is everything not closed that does not wait on the owner, with a status
 * or without one (a note, a recipe). Upcoming is soonest first (the old reminders); the rest newest
 * first.
 */
export function itemsOf(items: readonly WorkItem[], tab: WorkTab, now: number): WorkItem[] {
  switch (tab) {
    case 'waiting':
      return items.filter(waitsOnOwner);
    case 'open':
      return items.filter((it) => !isClosed(it) && !waitsOnOwner(it));
    case 'upcoming':
      return items
        .filter((it) => !!it.remindAt && !isClosed(it) && Date.parse(it.remindAt) > now)
        .sort((a, b) => Date.parse(a.remindAt!) - Date.parse(b.remindAt!));
    case 'done':
      return items.filter(isClosed);
  }
}

/** The open items in no collection, newest first: the top level's own section. */
export function looseItems(items: readonly WorkItem[]): WorkItem[] {
  return items.filter((it) => !it.collection && !isClosed(it) && !waitsOnOwner(it));
}

/** The kind column of an item row: its type's own short word, or its name cut to five letters. */
export function kindWord(item: WorkItem, type: WorkType | undefined): string {
  return type?.short || item.type.slice(0, 5);
}

/** The sub-line of an item row: what it waits for or when, then where it came from. */
export function itemSub(item: WorkItem, now: number): string {
  const parts: string[] = [];
  if (item.call) parts.push(`drafted by ${byWords(item.by)}`);
  if (item.remindAt && item.status !== 'done' && item.status !== 'dropped') {
    const at = Date.parse(item.remindAt);
    parts.push(
      at > now ? `due ${dueIn(item.remindAt, now)}` : `due ${dayWord(item.remindAt, now)} ${clock(item.remindAt)}`,
    );
  }
  if (item.place) parts.push(item.place);
  if (!parts.length && item.body) parts.push(firstLine(item.body));
  return parts.join(' · ');
}

/** What the row's end says: its status in a word, when it has one. */
export function statusWord(
  item: WorkItem,
): { word: string; state: 'allow' | 'ask' | 'off' | 'danger'; hollow: boolean } | null {
  if (item.popped && item.unread) return { word: 'DUE', state: 'ask', hollow: false };
  switch (item.status) {
    case 'waiting':
      return { word: 'WAITING', state: 'ask', hollow: false };
    case 'in-progress':
      return { word: 'RUNNING', state: 'allow', hollow: false };
    case 'open':
      return { word: 'OPEN', state: 'off', hollow: true };
    case 'done':
      return { word: 'DONE', state: 'allow', hollow: false };
    case 'dropped':
      return { word: 'DROPPED', state: 'off', hollow: false };
  }
  return null;
}

/** A watch that follows an item, as its row says it: the cell at its end and its sub-line. */
export interface WatchRow {
  name: string;
  title: string;
  /** Its request waits: the row ends in REVIEW instead of a cell. */
  pending: boolean;
  cell: { word: string; state: 'allow' | 'ask' | 'off' | 'danger' };
  sub: string;
}

/** The watches that follow an item, each with where it stands. A pending one says it waits for the
    owner and ends in REVIEW: until it is accepted it never runs. */
export function watchRows(watches: readonly Widget[], itemId: string, now: number): WatchRow[] {
  return watches
    .filter((w) => w.kind === 'watch' && w.item === itemId)
    .map((w) => {
      const ran = w.lastRun ? `looked ${dayWord(w.lastRun, now)} ${clock(w.lastRun)}` : '';
      const row = (word: string, state: WatchRow['cell']['state'], sub: string): WatchRow => ({
        name: w.name,
        title: w.title || w.name,
        pending: w.status === 'pending',
        cell: { word, state },
        sub,
      });
      switch (w.status) {
        case 'pending':
          return row('waiting', 'ask', 'Waits for you to accept what it calls and does');
        case 'ok':
          return row('on', 'allow', ran || 'Not run yet');
        case 'error':
          return row('failed', 'danger', w.error || ran);
        case 'denied':
          return row('refused', 'danger', w.error || 'A call it was not given was refused');
        case 'ended':
          return row('ended', 'off', ran);
      }
      return row(w.status, 'off', ran);
    });
}

/** "who made it" for a history line or a source line: the owner, an agent, a chat. */
export function byWords(by: string | undefined): string {
  if (!by || by === 'owner') return 'You';
  if (by.startsWith('agent:')) return by.slice(6);
  if (by.startsWith('chat')) return 'Assistant';
  return by;
}

function firstLine(s: string): string {
  return (s.split('\n').find((l) => l.trim()) ?? '')
    .replace(/^#+\s*/, '')
    .trim()
    .slice(0, 90);
}
