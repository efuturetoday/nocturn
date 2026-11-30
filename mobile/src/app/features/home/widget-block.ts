import type { Block, Widget } from '../../core/protocol/nocturn-protocol';
import { frameBlock, type LiveBlock, type LiveState } from '../../shared/blocks/live';
import { clockText } from '../../shared/blocks/words';

/** A widget as the front panel draws it: its newest frame as a block, and what makes it live. */
export interface WidgetCell {
  name: string;
  block: Block;
  live: LiveBlock;
}

/** A widget from the wire (`widget.list`, `widget.update`) as a cell `app-block` draws compact. */
export function widgetCell(w: Widget): WidgetCell {
  return {
    name: w.name,
    block: frameBlock(w.view ?? '', w.model, w.title),
    live: {
      title: w.title,
      state: widgetState(w),
      waiting: w.status === 'pending',
      stale: !['ok', 'pending'].includes(w.status),
      controls: w.controls ?? [],
    },
  };
}

/** A widget's status as its cell shows it: ok is the time of its last run; a failure an LED and one
    line, never a wall of error text. */
export function widgetState(w: Widget): LiveState {
  switch (w.status) {
    case 'ok':
      return { state: 'allow', word: clockText(w.lastRun) || 'ok', hollow: false };
    case 'pending':
      return { state: 'ask', word: 'review', hollow: false, line: 'Waits for you to accept what it calls.' };
    case 'error':
      return { state: 'danger', word: 'failed', hollow: false, line: firstLine(w.error) || 'The last refresh failed.' };
    case 'denied':
      return {
        state: 'danger',
        word: 'denied',
        hollow: false,
        line: firstLine(w.error) || 'The permission tree refused a call. Review its request.',
      };
    case 'paused':
      return { state: 'off', word: 'paused', hollow: true, line: 'Paused while nobody looked; it runs again now.' };
    case 'idle':
      return { state: 'off', word: 'idle', hollow: true, line: 'Outside its time window.' };
    case 'ended':
      return { state: 'off', word: 'ended', hollow: true };
    default:
      return { state: 'off', word: w.status || 'unknown', hollow: true };
  }
}

function firstLine(s: string | undefined): string {
  const line = (s ?? '').split('\n')[0].trim();
  return line.length > 120 ? line.slice(0, 119) + '…' : line;
}

/** A widget's name made from a title: lower case, dashes, at most 48, unique among `taken`. */
export function nameFor(title: string, taken: readonly string[]): string {
  const base =
    title
      .toLowerCase()
      .normalize('NFKD')
      .replace(/[̀-ͯ]/g, '')
      .replace(/[^a-z0-9]+/g, '-')
      .replace(/^-+|-+$/g, '')
      .slice(0, 40) || 'widget';
  let name = base;
  for (let n = 2; taken.includes(name); n++) name = `${base}-${n}`;
  return name;
}
