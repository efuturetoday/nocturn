import { clock, dayWord } from '../../shared/time/words';
import type { Chat } from '../../core/protocol/nocturn-protocol';

/** User chats only (agent runs live under Automations), newest first. Date.parse, not a string
    compare: `updated` carries the daemon's offset, which does not sort lexically across a DST change. */
export function userChats(chats: readonly Chat[]): Chat[] {
  return chats.filter((c) => c.source !== 'agent').sort((a, b) => Date.parse(b.updated) - Date.parse(a.updated));
}

/** Chats matching a search (name or preview, case-insensitive). An empty query matches all. */
export function searchChats(chats: readonly Chat[], query: string): Chat[] {
  const q = query.trim().toLowerCase();
  if (!q) return [...chats];
  return chats.filter((c) => `${c.name} ${c.preview ?? ''}`.toLowerCase().includes(q));
}

/** The drawer's time column for a chat's last activity: its clock time today, `Yesterday`, the
    weekday within the week, then the date (`28 Nov`) — as a mailbox shows it. */
export function chatWhen(iso: string, now: number): string {
  const d = dayWord(iso, now);
  if (d === 'today') return clock(iso);
  if (d === 'yesterday') return 'Yesterday';
  return d;
}
