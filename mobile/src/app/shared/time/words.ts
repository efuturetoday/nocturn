/** Words for an instant on screen: its clock time, its day, how far ahead it is. */

const pad = (n: number): string => String(n).padStart(2, '0');

/** Clock time of an instant: `07:02`. Empty for an unreadable one. */
export function clock(iso: string | undefined): string {
  const t = iso ? new Date(iso) : null;
  return t && !isNaN(t.getTime()) ? `${pad(t.getHours())}:${pad(t.getMinutes())}` : '';
}

/** "today", "yesterday", "Tue" or a date: the day of an instant relative to now. */
export function dayWord(iso: string | undefined, now: number): string {
  const t = iso ? new Date(iso) : null;
  if (!t || isNaN(t.getTime())) return '';
  const start = (d: Date): number => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
  const days = Math.round((start(new Date(now)) - start(t)) / 86_400_000);
  if (days === 0) return 'today';
  if (days === 1) return 'yesterday';
  if (days === -1) return 'tomorrow';
  if (days > 1 && days < 7) return t.toLocaleDateString('en', { weekday: 'short' });
  return t.toLocaleDateString('en', { day: 'numeric', month: 'short' });
}

/** The key of a line keyed by its time, five characters at most so it keeps to a log line's or a
    row's key column: `07:02` today, `Yest`, `Tue` within the week, `28/11` before that. */
export function dayKey(iso: string | undefined, now: number): string {
  const d = dayWord(iso, now);
  if (d === 'today') return clock(iso);
  if (d === 'yesterday') return 'Yest';
  if (d === 'tomorrow') return 'Tmrw';
  return d.length <= 3 ? d : new Date(iso!).toLocaleDateString('en-GB', { day: '2-digit', month: '2-digit' });
}

/** A reminder's due phrase: `in 2 h`, `tomorrow`, a date. */
export function dueIn(iso: string, now: number): string {
  const at = Date.parse(iso);
  if (isNaN(at)) return '';
  const s = Math.round((at - now) / 1000);
  if (s < 60) return 'now';
  const m = Math.round(s / 60);
  if (m < 60) return `in ${m} min`;
  const h = Math.round(m / 60);
  if (h < 24) return `in ${h} h`;
  return dayWord(iso, now);
}

/** `now`, `5 min`, `2 h`, `1 d`, `3 w`: the value column's relative time. */
export function relativeTime(iso: string | undefined, now: number): string {
  if (!iso) return 'never';
  const t = Date.parse(iso);
  if (Number.isNaN(t)) return 'never';
  const s = Math.max(0, (now - t) / 1000);
  if (s < 90) return 'now';
  if (s < 3600) return `${Math.round(s / 60)} min`;
  if (s < 23.5 * 3600) return `${Math.round(s / 3600)} h`;
  if (s < 14 * 86400) return `${Math.round(s / 86400)} d`;
  return `${Math.round(s / (7 * 86400))} w`;
}
