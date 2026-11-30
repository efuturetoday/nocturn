import type {
  Audio,
  ChatSnapshot,
  Image,
  Message,
  MessageContext,
  ServerEvent,
  ChatTool,
  ToolNode,
} from '../protocol/nocturn-protocol';
import type { ChatMessageView, ToolView } from './chat-view';

/**
 * The ONE pure fold of a chat's rendered state — no Angular, no signals. Both entry points reduce
 * into the SAME `ChatView` by the SAME builders, so the snapshot path and the live-stream path can
 * never drift:
 *   • `seed(snapshot)` — the initial state from a `chat.snapshot` (persisted transcript + per-turn
 *     tool forest + the running turn).
 *   • `applyEvent(view, event, now)` — one live event folded onto the state.
 * `ChatService` is a thin signal shell over these; the templates bind its derived view. Because this
 * module is data-in/data-out it is unit-testable in isolation, and the convergence test (a live
 * sequence vs the snapshot of its end state) pins the two paths together.
 */

/** The assembled render state of the one active chat. */
export interface ChatView {
  messages: ChatMessageView[];
  running: boolean; // a turn is streaming (drives the cancel button + composer)
  /** Why the last message was refused before any turn began (an `error` event while it waited for its
      turn): the transcript tells it as a failed turn. Cleared by the next submit. */
  failed?: string;
  /** The turn waited for was asked for with `chat.retry`: a refusal of it leaves the failed turn as
      the daemon keeps it, where a refused message never reached the chat. Cleared by the next submit. */
  retried?: boolean;
}

export const EMPTY: ChatView = { messages: [], running: false };

// ── snapshot → initial state ─────────────────────────────────────────────────

/**
 * Build the initial view from a `chat.snapshot`: the finished turns from the transcript + forest,
 * then the running turn (if any) folded on top. The in-flight turn is NOT in the transcript yet — it
 * arrives as its raw material (`inflightInput` + `inflightEvents`) which we replay through the SAME
 * `applyEvent` as the live stream, so a reopen mid-turn and a live turn render identically (its tools
 * get live `l` keys, so a following live ToolEnd updates them in place). `now` seeds a still-open
 * call's live timer. A running turn always shows its assistant bubble even before its first event
 * streams (the Submit→turnStart window), so the composer state matches.
 */
export function seed(snap: ChatSnapshot, now: number): ChatView {
  let view: ChatView = { messages: buildSnapshotMessages(snap.messages, snap.tools ?? []), running: false };
  if (!snap.inflightRunning) return view;
  if (snap.inflightInput || snap.inflightImages?.length || snap.inflightAudio || snap.inflightContext) {
    view = pushUser(view, snap.inflightInput ?? '', snap.inflightImages, snap.inflightAudio, snap.inflightContext);
  }
  for (const e of snap.inflightEvents ?? []) view = applyEvent(view, e, now);
  const last = view.messages[view.messages.length - 1];
  if (!last || last.role !== 'assistant' || !last.pending) {
    view = {
      ...view,
      messages: [...view.messages, { role: 'assistant', content: '', thinking: '', tools: [], pending: true }],
    };
  }
  return { ...view, running: true };
}

// ── live event → next state ──────────────────────────────────────────────────

/**
 * Fold one live event onto the view. Only frame-0 (top-level) events drive the visible answer bubble;
 * nested frames feed tool nesting via `applyTool`. `now` (ms epoch) seeds a starting call's live
 * timer — passed in so this stays pure and testable. Events the model does not render return the view
 * unchanged. Caller routes by chatId (event → active chat) before calling; that is transport routing,
 * not view state.
 */
export function applyEvent(view: ChatView, e: ServerEvent, now: number): ChatView {
  switch (e.type) {
    case 'chat.turnStart':
      // The assistant bubble is opened HERE, not inferred from the first token — so a locally sent
      // turn and a backend-initiated one (wake resume, agent run, another device) render identically.
      return e.frame === 0 ? openAssistant(view) : view;
    case 'chat.token':
      return e.frame === 0 ? appendAssistant(view, (m) => ({ ...m, content: m.content + e.text })) : view;
    case 'chat.thinking':
      return e.frame === 0 ? appendAssistant(view, (m) => ({ ...m, thinking: m.thinking + e.text })) : view;
    case 'chat.tool':
      return applyTool(view, e, now);
    case 'chat.retried':
      // The daemon dropped the failed turn to run it again (chat.retry, from this device or another):
      // its partial answer goes, the owner's message stays, and the turn that replaces it streams next.
      return retryTurn(view);
    case 'chat.turnEnd':
      if (e.frame !== 0) return view;
      return { ...appendAssistant(view, (m) => ({ ...m, error: e.err, pending: false })), running: false };
    case 'error': {
      // An error while a sent message still waits for its turn (no answer bubble yet): the daemon
      // refused it. Nothing will end the turn, so it ends here; the text stays for the transcript.
      if (!view.running || view.messages.at(-1)?.role !== 'user') return view;
      return { ...view, running: false, failed: e.text };
    }
    default:
      return view;
  }
}

/** The view of a failed turn asked to run again: what it left after the owner's last message is taken
    away, and the chat runs. The same on the device that asked (at once) and on every device told by
    `chat.retried`, so applying it twice changes nothing. */
export function retryTurn(view: ChatView): ChatView {
  const own = view.messages.map((m) => m.role).lastIndexOf('user');
  const messages = own < 0 ? view.messages : view.messages.slice(0, own + 1);
  return { ...view, messages, running: true, failed: undefined };
}

/** Optimistically echo the user's message as its bubble (running is set by the caller). A voice
    note's content is its transcript; a context is what the message carried for the model. */
export function pushUser(
  view: ChatView,
  content: string,
  images?: Image[],
  audio?: Audio,
  context?: MessageContext,
): ChatView {
  return { ...view, messages: [...view.messages, userBubble(content, images, audio, context)] };
}

/** The line a message's context stands as: its label, `With context` when it has none, '' for a
    message without one. The terminal's fold says the same (transcript.AboutOf). */
export function aboutOf(context: MessageContext | undefined): string {
  if (!context?.text) return '';
  return context.label || 'With context';
}

// ── bubble builders (shared by seed + the live fold) ─────────────────────────

function userBubble(content: string, images?: Image[], audio?: Audio, context?: MessageContext): ChatMessageView {
  const bubble: ChatMessageView = { role: 'user', content, thinking: '', tools: [], pending: false };
  return {
    ...bubble,
    ...(images?.length ? { images } : {}),
    ...(audio ? { audio } : {}),
    ...(context?.text ? { context } : {}),
  };
}

/** Open a fresh pending assistant bubble unless the last one already is one. */
function openAssistant(view: ChatView): ChatView {
  const ms = view.messages;
  const last = ms[ms.length - 1];
  if (last && last.role === 'assistant' && last.pending) return view;
  return { ...view, messages: [...ms, { role: 'assistant', content: '', thinking: '', tools: [], pending: true }] };
}

/** Apply `fn` to the last bubble iff it is the assistant turn currently streaming. */
function appendAssistant(view: ChatView, fn: (m: ChatMessageView) => ChatMessageView): ChatView {
  const ms = view.messages;
  if (!ms.length) return view;
  const i = ms.length - 1;
  if (ms[i].role !== 'assistant') return view;
  const next = ms.slice();
  next[i] = fn(next[i]);
  return { ...view, messages: next };
}

/** Match a tool start/end by id on the active assistant turn; nesting comes from the enclosing frame.
    The pictures a top-level call made (an image tool's, or a script's that called one) go to the
    answer, as its result message carries them in the transcript. */
function applyTool(view: ChatView, e: ChatTool, now: number): ChatView {
  return appendAssistant(view, (m) => withMade(applyToolView(m, e, now), e.frame === 0 ? e.images : undefined));
}

/** The bubble with the pictures a call made after the ones it has. */
function withMade(m: ChatMessageView, images: readonly Image[] | undefined): ChatMessageView {
  return images?.length ? { ...m, images: [...(m.images ?? []), ...images] } : m;
}

function applyToolView(m: ChatMessageView, e: ChatTool, now: number): ChatMessageView {
  const parent = e.frame ? m.tools.find((t) => t.key === `l${e.frame}`) : undefined;
  const key = `l${e.id}`;
  const prev = m.tools.find((t) => t.key === key);
  const running = e.phase === 'start';
  const tv: ToolView = {
    key,
    tool: e.tool,
    args: e.args,
    result: e.result,
    err: e.err,
    running,
    depth: parent ? parent.depth + 1 : 0,
    id: e.id,
    parentId: e.frame || undefined, // enclosing call (0 = top-level); lets the parked branch reach ancestors
    // startedAt drives the live ticking timer WHILE running; on end the daemon's exact durationMs
    // freezes it (more accurate than a client clock, and it matches the reloaded snapshot).
    startedAt: prev?.startedAt ?? (running ? now : undefined),
    durationMs: running ? undefined : e.durationMs,
    ...(e.blocks?.length ? { blocks: e.blocks } : {}),
  };
  const idx = m.tools.findIndex((t) => t.key === key);
  const tools = idx >= 0 ? m.tools.map((t, i) => (i === idx ? tv : t)) : [...m.tools, tv];
  return { ...m, tools };
}

// ── snapshot transcript → bubbles (pure, was chat-snapshot.ts) ───────────────

/**
 * Build snapshot messages from the persisted transcript + the per-turn tool forest. Turns are 1:1
 * with the transcript's user messages, so `forest[turn]` is the NESTED tool tree for that turn —
 * restoring the same depth/parent nesting the live stream shows, including nested host-bridge and
 * sub-agent calls the flat transcript loses. One assistant TURN spans several stored messages
 * (assistant(tool_calls) · tool(result) · assistant(text)) but is ONE bubble: consecutive assistant
 * messages merge, broken by a user message (which advances the turn index). The pictures its tool
 * results carry are the bubble's, as the live stream's top-level ends hand them over. Matches the
 * live render.
 */
export function buildSnapshotMessages(messages: Message[], forest: ToolNode[][]): ChatMessageView[] {
  const out: ChatMessageView[] = [];
  let current: ChatMessageView | null = null;
  let turn = -1;
  for (const m of messages) {
    // A tool result's pictures are the answer's: the call made them in this turn.
    if (m.role === 'tool' && current && m.images?.length) {
      current.images = [...(current.images ?? []), ...m.images];
    }
    if (m.role === 'tool' || m.role === 'system') continue;
    if (m.role === 'user') {
      turn++;
      current = null;
      out.push(userBubble(m.content ?? '', m.images, m.audio, m.context));
      continue;
    }
    // A later assistant message of the same turn: merge its text. Its tools were already covered by
    // the turn's forest group (which spans every round of the turn).
    if (current) {
      if (m.content) current.content = current.content ? current.content + '\n' + m.content : m.content;
      continue;
    }
    // First assistant message of the turn: its tools are the whole turn's nested forest group.
    current = {
      role: 'assistant',
      content: m.content ?? '',
      thinking: '',
      tools: buildForestTools(forest[turn] ?? []),
      pending: false,
    };
    out.push(current);
  }
  return out;
}

/**
 * Build the rendered tool forest for a FINISHED turn from its persisted nodes: depth is the length of
 * the parent chain, id/parentId are restored so the render nests exactly like the live path. Nodes are
 * in start order, so parents precede children. Snapshot (`s`) keys, never running — a running turn's
 * tools come from the replayed live events (`applyEvent`), not from here.
 */
export function buildForestTools(nodes: ToolNode[]): ToolView[] {
  const byId = new Map<number, ToolNode>(nodes.map((n) => [n.id, n]));
  const depthOf = (n: ToolNode): number => {
    let d = 0;
    let p = n.parent;
    const seen = new Set<number>(); // guard against a malformed cycle
    while (p && !seen.has(p)) {
      seen.add(p);
      const parent = byId.get(p);
      if (!parent) break;
      d++;
      p = parent.parent;
    }
    return d;
  };
  return nodes.map((n) => ({
    key: `s${n.id}`,
    tool: n.tool,
    args: n.args,
    result: n.result,
    err: n.err,
    running: false,
    depth: depthOf(n),
    id: n.id,
    parentId: n.parent || undefined,
    durationMs: n.durationMs,
    ...(n.blocks?.length ? { blocks: n.blocks } : {}),
  }));
}
