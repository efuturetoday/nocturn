/**
 * The scripted daemon behind the demo. It answers `ClientCommand`s with `ServerEvent`s and nothing
 * else — no Angular, no DOM, no timers of its own — so the whole app's state can be driven from it
 * and it can be tested as a plain function of commands.
 *
 * It is deliberately a DAEMON and not a mock UI: the app's own reducers (`chat-model.ts`,
 * ApprovalService, ChatListService, …) render what comes out of here, over the same wire types the
 * real daemon uses. A demo cannot therefore show a screen the real app could not produce, and a
 * protocol change breaks the demo's test rather than the demo silently.
 *
 * This file is the dispatcher and the shared mechanics only. The world itself is split by domain
 * under `data/` (the contract is `demo-domain.ts`): each domain holds its data and answers its own
 * commands, and `handle` offers a command to the domains in `DOMAINS` order until one takes it.
 *
 * Two details are load-bearing:
 *
 *   • **Coming to the foreground presents every open question** (`presence.set`, `data/approvals.ts`),
 *     as the real daemon does: the approval sheet opens on them, and Later puts them in the Inbox.
 *   • **A turn is streamed, then parked at the approval.** The turn's remaining steps run only when
 *     `approval.resolve` arrives, on the allow branch or the deny branch — which is the one thing
 *     the app exists to demonstrate.
 *
 * A running turn is identified by a sequence number per chat, so `chat.cancel` (or a second submit)
 * invalidates the steps still scheduled instead of trying to unschedule them.
 */

import type { Chat, ClientCommand, ServerEvent, Source } from '../protocol/nocturn-protocol';
import type { DemoChat, DemoContext, DemoDomain, DemoDomainFactory, DemoInboxSource, Step, Turn } from './demo-domain';
import { approvalsDomain } from './data/approvals';
import { automationsDomain } from './data/automations';
import { chatDomain } from './data/chat';
import { blocksDomain } from './data/blocks';
import { chatMediaDomain } from './data/chat-media';
import { extensionsDomain } from './data/extensions';
import { permissionsDomain } from './data/permissions';
import { secretsDomain } from './data/secrets';
import { DEMO_WORKSPACE, settingsDomain } from './data/settings';
import { voiceDomain } from './data/voice';
import { widgetsDomain } from './data/widgets';
import { workDomain } from './data/work';

/** What the daemon needs from its transport: a way out, a clock, and a way to defer. */
export interface DemoHost {
  emit(event: ServerEvent): void;
  schedule(delayMs: number, fn: () => void): void;
  now(): number;
}

/**
 * The domains, in the order a command is offered to them. Order matters only where two domains
 * answer the same command: `approval.resolve` names either the live conversation's approval or a
 * chat turn's, so voice comes before approvals and takes its own id first. Chat media sees every
 * chat command before the chats do, to settle a model chosen before a chat's first message onto it.
 * The chats seed the shared store in this order too — user chats, then the agent runs.
 */
const DOMAINS: readonly DemoDomainFactory[] = [
  voiceDomain,
  chatMediaDomain,
  chatDomain,
  blocksDomain,
  approvalsDomain,
  automationsDomain,
  extensionsDomain,
  settingsDomain,
  secretsDomain,
  permissionsDomain,
  workDomain,
  widgetsDomain,
];

const WS = DEMO_WORKSPACE.name;

export class DemoDaemon {
  private readonly chats: DemoChat[] = [];
  /** The live turn per chat id. */
  private readonly turns = new Map<string, Turn>();
  private readonly inbox: DemoInboxSource[] = [];
  private seq = 0;
  private minted = 0;
  private readonly domains: DemoDomain[];

  constructor(private readonly host: DemoHost) {
    const ctx: DemoContext = {
      ws: WS,
      now: () => this.host.now(),
      emit: (event) => this.host.emit(event),
      soon: (event) => this.soon(event),
      schedule: (delayMs, fn) => this.host.schedule(delayMs, fn),
      mint: (prefix) => this.mint(prefix),
      chats: this.chats,
      turns: this.turns,
      inbox: this.inbox,
      beginTurn: (chatId, input, approvalId) => this.beginTurn(chatId, input, approvalId),
      run: (chatId, turn, steps, done) => this.run(chatId, turn, steps, done),
      finish: (chatId, turn, err) => this.finish(chatId, turn, err),
      ensureChat: (id, text) => this.ensureChat(id, text),
      metasOf: (kind) => this.metasOf(kind),
    };
    this.domains = DOMAINS.map((make) => make(ctx));
  }

  /** Route one command. Unknown commands are ignored — the real daemon answers `error`, but there is
      nothing a reviewer could do with it and a toast would only look like a fault. */
  handle(cmd: ClientCommand): void {
    for (const domain of this.domains) if (domain.handle(cmd)) return;
  }

  // ── running a turn ─────────────────────────────────────────────────────────

  private beginTurn(chatId: string, input: string, approvalId?: string): Turn {
    const turn: Turn = { seq: ++this.seq, input, events: [], text: '', nodes: [], approvalId };
    this.turns.set(chatId, turn);
    return turn;
  }

  /**
   * Play a step list against a chat, dropping everything if the turn was superseded meanwhile. Each
   * emitted event is also recorded on the turn: the frame-0 tokens become the persisted assistant
   * message and the finished tool calls become its forest, so the snapshot after the turn is exactly
   * what streamed rather than a second, hand-written version of it.
   */
  private run(chatId: string, turn: Turn, steps: Step[], done?: () => void): void {
    const seq = turn.seq;
    let at = 0;
    for (const step of steps) {
      at += step.after;
      this.host.schedule(at, () => {
        if (this.turns.get(chatId)?.seq !== seq) return;
        this.record(turn, step.event);
        this.host.emit(step.event);
      });
    }
    this.host.schedule(at + 1, () => {
      if (this.turns.get(chatId)?.seq !== seq) return;
      done?.();
    });
  }

  private record(turn: Turn, event: ServerEvent): void {
    turn.events.push(event);
    if (event.type === 'chat.token' && event.frame === 0) turn.text += event.text;
    if (event.type === 'chat.tool' && event.phase === 'end') {
      turn.nodes.push({
        id: event.id,
        parent: event.frame,
        tool: event.tool,
        args: event.args,
        result: event.result,
        err: event.err,
        durationMs: event.durationMs,
      });
    }
  }

  /**
   * Persist a finished turn into the transcript so reopening the chat shows it. The RUNNING turn is
   * deliberately not in `messages` until here — that is the real daemon's rule (the transcript
   * persists at turn end), and it is what keeps a mid-turn `chat.open` from showing the user's
   * message twice: once from the transcript and once from `inflightInput`.
   */
  private finish(chatId: string, turn: Turn, err?: string): void {
    this.turns.delete(chatId);
    const chat = this.chats.find((c) => c.meta.id === chatId);
    if (!chat) return;
    // A failed turn leaves the owner's message and no answer; the chat's `err` says why, as the
    // daemon's does, until a later turn goes well.
    chat.messages.push({
      role: 'user',
      content: turn.input,
      ...(turn.images?.length ? { images: turn.images } : {}),
      ...(turn.audio ? { audio: turn.audio } : {}),
    });
    if (!err) chat.messages.push({ role: 'assistant', content: turn.text });
    chat.tools.push(turn.nodes);
    const updated = new Date(this.host.now()).toISOString();
    chat.meta = {
      ...chat.meta,
      updated,
      turns: chat.meta.turns + 1,
      preview: firstLine(err ? turn.input : turn.text),
      err,
    };
    this.host.emit({ type: 'chat.activity', ws: WS, chat: chat.meta });
  }

  // ── helpers ────────────────────────────────────────────────────────────────

  /** The chat for an id, creating it when the client minted a fresh one (an unknown id starts a
      chat — the same rule the real daemon keeps for `chat.submit`). */
  private ensureChat(id: string, text: string): DemoChat {
    const existing = this.chats.find((c) => c.meta.id === id);
    if (existing) return existing;
    const now = new Date(this.host.now()).toISOString();
    const chat: DemoChat = {
      meta: {
        id,
        name: firstLine(text),
        source: 'user',
        created: now,
        updated: now,
        read: now,
        turns: 0,
        preview: firstLine(text),
      },
      messages: [],
      tools: [],
    };
    this.chats.unshift(chat);
    this.host.emit({ type: 'chat.activity', ws: WS, chat: chat.meta });
    return chat;
  }

  private metasOf(kind: Source): Chat[] {
    return this.chats
      .filter((c) => c.meta.source === kind)
      .map((c) => c.meta)
      .sort((a, b) => b.updated.localeCompare(a.updated));
  }

  /** An id shaped like the daemon's (lowercase hex), counted rather than random so a test can
      predict it and two runs of the demo look the same. */
  private mint(prefix: string): string {
    return prefix + (++this.minted).toString(16).padStart(10, '0');
  }

  /** Reply on the next tick — a command is never answered synchronously inside `send`. */
  private soon(event: ServerEvent): void {
    this.host.schedule(0, () => this.host.emit(event));
  }
}

/** The list row's subtitle: the first non-empty line, trimmed to something that fits. */
function firstLine(text: string): string {
  const line = text.split('\n').find((l) => l.trim().length) ?? '';
  return line.trim().slice(0, 90);
}
