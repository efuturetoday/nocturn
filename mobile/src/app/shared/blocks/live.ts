import type { Block } from '../../core/protocol/nocturn-protocol';
import type { ControlAnswer } from '../../core/services/widget.service';
import type { Signal } from '../ui';

/** Where a live block stands, as its LED cell shows it: the state colour, the word, and whether the
    LED is hollow (nothing set, nothing wrong). */
export interface LiveState {
  state: Signal;
  word: string;
  hollow: boolean;
  /** One line under the title when the state needs saying (why it failed, that it waits). */
  line?: string;
}

/** One control of a live block as it shows now: its kind (`BLOCK_CONTROLS`) and its model. */
export interface LiveControl {
  kind: string;
  model: unknown;
}

/** Use control `index` of a live block with the input its kind takes; resolves with what it answered.
    The place that shows the block says where that goes (Home: `widget.control`). */
export type UseLiveControl = (index: number, input?: Record<string, unknown>) => Promise<ControlAnswer>;

/**
 * What a live block adds to the block it draws (ADR-40): what the place calls it, its state, and its
 * controls. The block's body is its newest frame (`frameBlock`); an empty body is a live block that
 * has drawn nothing yet. The shell draws all of it; whoever shows the block makes it from the wire.
 */
export interface LiveBlock {
  /** What the place calls it, on its cap line: a widget's title. */
  title: string;
  state: LiveState;
  /** Its request waits for the owner: the cap line offers Review instead of the word. */
  waiting: boolean;
  /** Its frame is not current (it failed, was refused, is paused): drawn quieter under its state. */
  stale: boolean;
  controls: readonly LiveControl[];
}

/**
 * A live view's frame as a block: a view that hands a block of its own (a chart view's model is
 * `{block}`, the very block `show_chart` makes) is that block; any other model is the body of a block
 * of the view's kind, written as JSON. No model yet is an empty body. Nothing here names a kind.
 */
export function frameBlock(kind: string, model: unknown, title: string): Block {
  const carried = (model as { block?: unknown } | null | undefined)?.block;
  if (isBlock(carried)) return { ...carried, title: carried.title || title };
  return { kind, title, body: model === undefined || model === null ? '' : JSON.stringify(model) };
}

function isBlock(v: unknown): v is Block {
  return !!v && typeof v === 'object' && typeof (v as Block).kind === 'string' && typeof (v as Block).body === 'string';
}
