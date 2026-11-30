/** How the glance kinds (stat, countdown, status) write their figures and size their glyphs, and the
    time of day a live block's cap line shows. */
import type { Trend, WidgetSize } from '../../core/protocol/nocturn-protocol';

/** A stat's value as text: a number with the digits the answer carried (at most three), a word as
    it is, a dash for nothing. */
export function numberText(v: unknown): string {
  if (v === null || v === undefined || v === '') return '–';
  if (typeof v === 'number') return Number.isInteger(v) ? String(v) : String(Math.round(v * 1000) / 1000);
  if (typeof v === 'boolean') return v ? 'yes' : 'no';
  return String(v);
}

/** A trend as an arrow and the change, `▼ 0.02`, with what a screen reader says. Flat is `= 0`. */
export function trendText(t: Trend | undefined): { text: string; aria: string } | null {
  if (!t) return null;
  const by = numberText(Math.abs(t.delta));
  if (t.direction === 'up') return { text: `▲ ${by}`, aria: `up ${by} since the run before` };
  if (t.direction === 'down') return { text: `▼ ${by}`, aria: `down ${by} since the run before` };
  return { text: '= 0', aria: 'unchanged since the run before' };
}

/** How long until a moment, as a countdown reads it: `NOW`, `45 S`, `12 MIN`, `2 H 05`, `3 D`. */
export function untilText(seconds: number): string {
  if (seconds <= 0) return 'now';
  if (seconds < 60) return `${Math.ceil(seconds)} s`;
  const min = Math.floor(seconds / 60);
  if (min < 60) return `${min} min`;
  const h = Math.floor(min / 60);
  if (h < 48) return `${h} h ${String(min % 60).padStart(2, '0')}`;
  return `${Math.floor(h / 24)} d`;
}

/** A time of day, `14:05`, in the device's zone. */
export function clockText(iso: string | undefined): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
}

/** A glance's glyph's side in px: beside a small cell's figure (`title`) 28, beside a big one 40. */
export function glyphSize(compact: WidgetSize | null): number {
  return compact === 'small' ? 28 : 40;
}
