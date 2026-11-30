import type { ChatMessageView, ToolView } from '../../core/services/chat-view';
import type { Block } from '../../core/protocol/nocturn-protocol';

/**
 * How one assistant turn is laid out on the page: its text in pieces, with the tool work as log
 * lines between them where it happened. Pure: the view model in, the segments out.
 *
 * A turn's text and its tools arrive as two separate things (`content` and `tools`), so where a
 * step sat in the text is not in the view model. The page remembers it instead: the length the
 * text had when a top-level call started (`offsets`, kept by `TranscriptMemory`). A turn reloaded
 * from a snapshot has no such memory and gets every step before its text, which is where the work
 * happened in most turns.
 *
 * What a call showed (a chart, a table, a diagram, a page) is a block of its own right after the
 * call's line. A call that did nothing but show (`show_chart` and its siblings) has no line at all:
 * the box is the record that it ran.
 */

/** What a log line says about its steps, which also picks its key. */
export type StepState = 'ok' | 'run' | 'wait' | 'denied' | 'failed';

/** One log line: a group of finished steps, or one step that runs, waits, was denied or failed. */
export interface StepLine {
  /** Stable track id: the key of the first call in it. */
  key: string;
  state: StepState;
  /** The sentence the line shows ("ran a script · read api.github.com"). */
  text: string;
  /** Finished lines: the sum of their top-level calls' durations. */
  durationMs?: number;
  /** A running line: when its call started, for the live timer. */
  startedAt?: number;
  /** The waiting call's id, which names the approval it waits on. */
  frame?: number;
  /** Every call the line covers, nested calls included, in start order: what its sheet shows. */
  tools: ToolView[];
}

export type Segment =
  | { kind: 'text'; key: string; text: string }
  | { kind: 'line'; key: string; line: StepLine }
  | { kind: 'block'; key: string; block: Block };

/** One top-level call and the calls it made. */
interface Tree {
  root: ToolView;
  calls: ToolView[];
  offset: number;
}

/**
 * Lay out a turn. `offsets` maps a top-level call's key to the text length it started at (missing:
 * 0); `waiting` holds the ids of the calls an open approval names.
 */
export function layoutTurn(
  message: Pick<ChatMessageView, 'content' | 'tools'>,
  offsets: ReadonlyMap<string, number>,
  waiting: ReadonlySet<number>,
): Segment[] {
  const content = message.content;
  const trees = treesOf(message.tools).map((t) => ({
    ...t,
    offset: Math.min(content.length, Math.max(0, offsets.get(t.root.key) ?? 0)),
  }));
  // Stable: calls that started at the same point keep their start order.
  trees.sort((a, b) => a.offset - b.offset);

  const out: Segment[] = [];
  let cursor = 0;
  let pendingOk: Tree[] = [];
  const flushOk = (): void => {
    if (pendingOk.length) out.push(lineSegment(okLine(pendingOk)));
    pendingOk = [];
  };

  for (const tree of trees) {
    if (tree.offset > cursor) {
      const text = content.slice(cursor, tree.offset);
      if (text.trim()) {
        flushOk();
        out.push({ kind: 'text', key: `t${cursor}`, text });
      }
      cursor = tree.offset;
    }
    const state = stateOf(tree, waiting);
    const shown = blockSegments(tree);
    if (state === 'ok' && shown.length && tree.calls.length === 1) {
      flushOk();
      out.push(...shown);
      continue;
    }
    if (state === 'ok') {
      pendingOk.push(tree);
      if (shown.length) {
        flushOk();
        out.push(...shown);
      }
      continue;
    }
    flushOk();
    out.push(lineSegment(singleLine(tree, state, waiting)));
    out.push(...shown);
  }
  flushOk();

  const tail = content.slice(cursor);
  if (tail.trim()) out.push({ kind: 'text', key: `t${cursor}`, text: tail });
  return out;
}

/** The blocks a tree's calls showed, in the order the calls started. */
function blockSegments(tree: Omit<Tree, 'offset'>): Segment[] {
  return tree.calls.flatMap((c) =>
    (c.blocks ?? []).map((block, i) => ({ kind: 'block' as const, key: `b${c.key}.${i}`, block })),
  );
}

function lineSegment(line: StepLine): Segment {
  return { kind: 'line', key: line.key, line };
}

/** Group the flat, start-ordered tool list into top-level calls with their nested calls. */
function treesOf(tools: ToolView[]): Omit<Tree, 'offset'>[] {
  const trees: Omit<Tree, 'offset'>[] = [];
  const rootOf = new Map<number, Omit<Tree, 'offset'>>();
  for (const t of tools) {
    const parent = t.parentId != null ? rootOf.get(t.parentId) : undefined;
    if (t.depth > 0 && parent) {
      parent.calls.push(t);
      if (t.id != null) rootOf.set(t.id, parent);
      continue;
    }
    const tree = { root: t, calls: [t] };
    trees.push(tree);
    if (t.id != null) rootOf.set(t.id, tree);
  }
  return trees;
}

/** Waiting anywhere in the tree wins; then the root's own outcome; then still running. A nested
    call that failed while its script carried on is the script's business, not the line's. */
function stateOf(tree: Omit<Tree, 'offset'>, waiting: ReadonlySet<number>): StepState {
  if (tree.calls.some((c) => c.id != null && waiting.has(c.id))) return 'wait';
  if (tree.root.err) return isDenial(tree.root.err) ? 'denied' : 'failed';
  if (tree.calls.some((c) => c.running)) return 'run';
  return 'ok';
}

/** The gate's refusal ("gate: denied", the demo's "denied by the human") against any other failure. */
export function isDenial(err: string): boolean {
  return /\bdenied\b/i.test(err);
}

/** A turn that ended because the owner stopped it ("cancelled", "context canceled"). */
export function isStop(err: string): boolean {
  return /\bcancel/i.test(err);
}

function okLine(trees: Tree[]): StepLine {
  const calls = trees.flatMap((t) => t.calls);
  const durations = trees.map((t) => t.root.durationMs).filter((d): d is number => d != null);
  return {
    key: trees[0].root.key,
    state: 'ok',
    text: summarise(calls),
    durationMs: durations.length ? durations.reduce((a, b) => a + b, 0) : undefined,
    tools: calls,
  };
}

function singleLine(tree: Tree, state: StepState, waiting: ReadonlySet<number>): StepLine {
  const line: StepLine = { key: tree.root.key, state, text: '', tools: tree.calls };
  switch (state) {
    case 'wait': {
      const asking = tree.calls.find((c) => c.id != null && waiting.has(c.id)) ?? tree.root;
      line.frame = asking.id;
      line.text = `waiting for you: ${callName(asking)}`;
      break;
    }
    case 'denied':
      line.text = `denied: ${callName(tree.root)}`;
      line.durationMs = tree.root.durationMs;
      break;
    case 'failed':
      line.text = `${callName(tree.root)} failed: ${firstLine(tree.root.err ?? '')}`;
      line.durationMs = tree.root.durationMs;
      break;
    case 'run': {
      const current = [...tree.calls].reverse().find((c) => c.running) ?? tree.root;
      line.text = callName(current);
      line.startedAt = tree.root.startedAt;
      break;
    }
  }
  return line;
}

// ── sentences ────────────────────────────────────────────────────────────────

/** What a finished call did, as a verb and its object; the same verb's objects are listed once. */
const VERBS: Record<string, (target: string) => [string, string]> = {
  http_read: (t) => ['read', t],
  http_write: (t) => ['wrote to', t],
  code_run: () => ['ran a script', ''],
  memory_write: (t) => ['saved', t],
  memory_read: (t) => ['read memory', t],
  memory_search: (t) => ['searched memory', t],
  web_search: (t) => ['searched', t],
};

/** Finished calls as one sentence: "ran a script · read api.github.com, immich.app". */
export function summarise(calls: ToolView[]): string {
  const order: string[] = [];
  const objects = new Map<string, string[]>();
  for (const c of calls) {
    const target = targetOf(c.args);
    const [verb, object] = VERBS[bareName(c.tool)]?.(target) ?? [identOf(c.tool), target];
    if (!objects.has(verb)) {
      objects.set(verb, []);
      order.push(verb);
    }
    const list = objects.get(verb)!;
    if (object && !list.includes(object)) list.push(object);
  }
  return order.map((v) => (objects.get(v)!.length ? `${v} ${objects.get(v)!.join(', ')}` : v)).join(' · ');
}

/** A call by its identifier and target: "http_write api.github.com", "portainer / deploy_stack". */
export function callName(t: ToolView): string {
  const target = targetOf(t.args);
  return target ? `${identOf(t.tool)} ${target}` : identOf(t.tool);
}

/** The tool as the owner reads it: no "builtin/" prefix, a server's tool as "server / tool". */
function identOf(tool: string): string {
  return tool
    .replace(/^builtin\//, '')
    .replace(/^mcp\//, '')
    .replace(/\//g, ' / ');
}

function bareName(tool: string): string {
  return tool.replace(/^builtin\//, '');
}

/** The one thing a call's arguments are about: a URL's host, a path, a query, else the first short
    string. Empty when there is nothing worth a word. */
export function targetOf(args?: string): string {
  if (!args) return '';
  let o: unknown;
  try {
    o = JSON.parse(args);
  } catch {
    return clip(args.replace(/\s+/g, ' ').trim());
  }
  if (!o || typeof o !== 'object') return '';
  const rec = o as Record<string, unknown>;
  if (typeof rec['url'] === 'string') {
    try {
      return new URL(rec['url']).host;
    } catch {
      return clip(rec['url']);
    }
  }
  for (const k of ['path', 'query', 'target', 'name', 'host']) {
    if (typeof rec[k] === 'string' && rec[k]) return clip(rec[k] as string);
  }
  return '';
}

function clip(s: string): string {
  return s.length > 48 ? s.slice(0, 47) + '…' : s;
}

function firstLine(s: string): string {
  return clip(s.split('\n')[0].trim());
}

/** A duration the way a log line shows it: `340ms` under a second, else `1.2s`. */
export function formatMs(ms: number): string {
  return ms < 1000 ? `${Math.round(ms)}ms` : `${(ms / 1000).toFixed(1)}s`;
}
