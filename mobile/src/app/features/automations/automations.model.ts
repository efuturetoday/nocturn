import { clock, dayWord, dueIn } from '../../shared/time/words';
import type { Agent, Chat } from '../../core/protocol/nocturn-protocol';
import type { Signal } from '../../shared/ui';

/** What the LED cell of an agent says. WAITING is a running agent whose run waits for an approval. */
export type AgentWord = 'OK' | 'WAITING' | 'IDLE' | 'RUNNING' | 'FAILED';

export interface AgentLamp {
  word: AgentWord;
  state: Signal;
  hollow: boolean;
}

const DAYS = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'];

const pad = (n: number): string => String(n).padStart(2, '0');

/**
 * How many minutes the phone's clock is ahead of the server's at an instant the server wrote, read
 * from the offset it wrote it with (Go writes a time in its own zone: `2026-11-30T07:00:00Z` from a
 * server on UTC, `…T07:00:00+01:00` from one in Berlin). 0 when the instant carries no offset.
 */
export function zoneShift(serverIso: string | undefined): number {
  const m = /(Z|([+-])(\d{2}):?(\d{2}))$/.exec(serverIso ?? '');
  const at = serverIso ? Date.parse(serverIso) : NaN;
  if (!m || isNaN(at)) return 0;
  const server = m[1] === 'Z' ? 0 : (m[2] === '-' ? -1 : 1) * (+m[3] * 60 + +m[4]);
  const phone = -new Date(at).getTimezoneOffset() || 0;
  return phone - server;
}

/**
 * A cron line in words. The common shapes read as sentences ("Daily at 07:00", "Weekdays at 09:30",
 * "Every 15 minutes"); anything else is shown as written, because a wrong sentence is worse than cron.
 * An agent with no schedule runs by hand only.
 *
 * A cron line means the server's wall clock. Given `next` (the next firing as the server wrote it,
 * with its offset), the time is said in the phone's clock, so "Daily at 08:00" and "next tomorrow
 * 08:00" agree when the server runs on UTC and the phone in Berlin. Where moving the time would move
 * a day-of-week rule to another day, it keeps the server's time and says so.
 */
export function cronWords(cron: string | undefined, next?: string): string {
  const c = (cron ?? '').trim();
  if (!c) return 'By hand only';
  const f = c.split(/\s+/);
  if (f.length !== 5) return c;
  const [min, hour, dom, mon, dow] = f;
  const n = (s: string): boolean => /^\d+$/.test(s);
  const shift = zoneShift(next);
  const every = /^\*\/(\d+)$/.exec(min);
  if (every && hour === '*' && dom === '*' && mon === '*' && dow === '*') return `Every ${every[1]} minutes`;
  if (n(min) && hour === '*' && dom === '*' && mon === '*' && dow === '*') {
    const m = (((+min + shift) % 60) + 60) % 60;
    return m === 0 ? 'Hourly' : `Hourly at :${pad(m)}`;
  }
  if (!n(min) || !n(hour) || dom !== '*' || mon !== '*') return c;
  const total = +hour * 60 + +min + shift;
  const crossesDay = Math.floor(total / 1440) !== 0;
  const local = ((total % 1440) + 1440) % 1440;
  const at = `${pad(Math.floor(local / 60))}:${pad(local % 60)}`;
  const serverAt = `${pad(+hour)}:${pad(+min)} server time`;
  if (dow === '*') return `Daily at ${at}`;
  const when = crossesDay ? serverAt : at;
  if (dow === '1-5') return `Weekdays at ${when}`;
  if (dow === '0,6' || dow === '6,0') return `Weekends at ${when}`;
  if (n(dow) && +dow <= 7) return `${DAYS[+dow % 7]}s at ${when}`;
  return c;
}

/** The lamp of an agent: running beats everything, then how the newest finished run went. */
export function agentLamp(a: Agent, waiting: boolean): AgentLamp {
  if (a.running) {
    return waiting
      ? { word: 'WAITING', state: 'ask', hollow: false }
      : { word: 'RUNNING', state: 'allow', hollow: false };
  }
  if (a.last?.err) return { word: 'FAILED', state: 'danger', hollow: false };
  if (a.last) return { word: 'OK', state: 'allow', hollow: false };
  return { word: 'IDLE', state: 'off', hollow: true };
}

/** "Daily at 07:00 · last run fine, 07:02": the second line of an agent row. */
export function agentSub(a: Agent, now: number): string {
  const when = cronWords(a.when, a.next);
  if (a.running) return `${when} · running now`;
  if (!a.last) return `${when} · never run`;
  const day = dayWord(a.last.at, now);
  const at = day === 'today' ? clock(a.last.at) : `${day} ${clock(a.last.at)}`;
  return `${when} · last run ${a.last.err ? 'failed' : 'fine'}, ${at}`;
}

/** How a run (a chat of the agent store) stands. */
export function runOutcome(c: Chat, agents: readonly Agent[]): 'running' | 'done' | 'failed' {
  if (agents.some((a) => a.running && a.runId === c.id)) return 'running';
  return c.err ? 'failed' : 'done';
}

/** Newest first. Date.parse, not a string compare: the instants carry offsets. */
export function runsOf(chats: readonly Chat[], agent?: string): Chat[] {
  return chats
    .filter((c) => c.source === 'agent' && (!agent || c.agent === agent))
    .sort((a, b) => Date.parse(b.updated) - Date.parse(a.updated));
}

/** "May do 4 things, asks for 1". */
export function mayWords(a: Agent): string {
  const n = a.tools?.length ?? 0;
  const things = `May do ${n} ${n === 1 ? 'thing' : 'things'}`;
  const p = a.pending?.length ?? 0;
  return p ? `${things}, asks for ${p}` : things;
}

/** The effort an agent reasons with, as a sentence. */
export function effortWords(effort: string | undefined): string {
  switch (effort) {
    case 'low':
      return 'Quick · low effort';
    case 'medium':
      return 'Standard · medium effort';
    case 'high':
      return 'Thorough · high effort';
    default:
      return effort ? `${effort} effort` : 'Workspace default';
  }
}

/** The next firing of an agent as words: "next tomorrow 07:00". */
export function nextWords(a: Agent, now: number): string {
  return a.next ? `next ${dayWord(a.next, now)} ${clock(a.next)}` : '';
}
