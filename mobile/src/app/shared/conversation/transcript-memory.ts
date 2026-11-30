import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { ConnectionService } from '../../core/services/connection.service';
import { ConversationService } from '../../core/services/conversation.service';
import { ChatListService } from '../../core/services/chat-list.service';
import type { ChatMessageView } from '../../core/services/chat-view';
import type { Chat } from '../../core/protocol/nocturn-protocol';
import type { TimedMessage } from './chat.contract';

/** How long a chat may take to arrive before the transcript says it could not load it. */
export const SNAPSHOT_TIMEOUT_MS = 10_000;

/**
 * What the transcript knows that the view model does not: when each message was written, and
 * where in a turn's text each step started. Both are noticed as the page sees them, keyed by chat
 * and message index, and kept for as long as the page lives. Provided by the chat page.
 *
 * Also whether the chat it asked for has arrived yet, which is what tells the loading state from
 * the empty one: the conversation service sends `chat.open` and folds the snapshot, but does not
 * say that it is still waiting for one.
 */
@Injectable()
export class TranscriptMemory {
  private readonly conn = inject(ConnectionService);
  private readonly convo = inject(ConversationService);
  private readonly chatList = inject(ChatListService);

  private readonly offsetsByMessage = new Map<string, Map<string, number>>();
  /** null: a message whose time is not known (a reloaded one without `at`). */
  private readonly stamps = new Map<string, number | null>();

  private readonly _awaiting = signal<string | null>(null);
  /** The chat whose snapshot was asked for and has not come yet. */
  readonly awaiting = this._awaiting.asReadonly();
  private readonly _failed = signal(false);
  /** The snapshot did not come in time, or the daemon answered with an error while we waited. */
  readonly failed = this._failed.asReadonly();
  private timer: ReturnType<typeof setTimeout> | undefined;

  constructor() {
    const off = this.conn.onEvent((e) => {
      if (e.type === 'chat.snapshot') {
        if (e.id !== this.convo.activeChatId()) return;
        this.takeSnapshotStamps(e.id, e.messages as TimedMessage[], e.inflightRunning ?? false);
        if (this._awaiting() === e.id) this.settle();
      } else if (e.type === 'error' && this._awaiting()) {
        this._failed.set(true);
      }
    });
    inject(DestroyRef).onDestroy(() => {
      off();
      clearTimeout(this.timer);
    });
  }

  /** The page is about to open `chatId`: wait for its snapshot. */
  expect(chatId: string): void {
    clearTimeout(this.timer);
    this._awaiting.set(chatId);
    this._failed.set(false);
    this.timer = setTimeout(() => {
      if (this._awaiting() === chatId) this._failed.set(true);
    }, SNAPSHOT_TIMEOUT_MS);
  }

  private settle(): void {
    clearTimeout(this.timer);
    this._awaiting.set(null);
    this._failed.set(false);
  }

  /**
   * When message `index` of `chatId` was written: from the snapshot when it came with one, else the
   * moment the page first saw it. Records on first sight, so call it while rendering the message.
   */
  stamp(chatId: string, index: number, now = Date.now()): number | null {
    const key = `${chatId}#${index}`;
    if (!this.stamps.has(key)) this.stamps.set(key, now);
    return this.stamps.get(key) ?? null;
  }

  /**
   * Where each of a turn's calls started in its text. A call first seen while the turn streams
   * started at the text's current length; one that was already finished the first time this turn
   * was seen (a reload, a reopen mid-turn) is put before the text. Records on first sight.
   */
  offsets(chatId: string, index: number, message: Pick<ChatMessageView, 'content' | 'tools' | 'pending'>) {
    const key = `${chatId}#${index}`;
    let map = this.offsetsByMessage.get(key);
    const firstSight = !map;
    if (!map) {
      map = new Map();
      this.offsetsByMessage.set(key, map);
    }
    for (const t of message.tools) {
      if (map.has(t.key)) continue;
      const live = message.pending && (t.running || !firstSight);
      map.set(t.key, live ? message.content.length : 0);
    }
    return map as ReadonlyMap<string, number>;
  }

  private takeSnapshotStamps(chatId: string, messages: TimedMessage[], inflight: boolean): void {
    const meta = this.chatList.chats().find((c) => c.id === chatId);
    const times = snapshotStamps(messages, inflight ? undefined : meta);
    times.forEach((t, i) => {
      const key = `${chatId}#${i}`;
      // A time the daemon stored wins; otherwise keep what this page saw live.
      if (t != null || !this.stamps.has(key)) this.stamps.set(key, t);
    });
    // The turn still running is not in the transcript: its messages were written before this page
    // saw them, at a time nobody sent.
    if (inflight) {
      for (const i of [times.length, times.length + 1]) {
        const key = `${chatId}#${i}`;
        if (!this.stamps.has(key)) this.stamps.set(key, null);
      }
    }
  }
}

/**
 * The time of each rendered message of a snapshot, in the order `buildSnapshotMessages` renders
 * them: a user message is one, and a turn's assistant messages merge into one, timed by the last of
 * them that says something. Without `at`, the chat's `created` times its first message and its
 * `updated` its last answer; anything else stays unknown.
 */
export function snapshotStamps(messages: TimedMessage[], meta?: Pick<Chat, 'created' | 'updated'>): (number | null)[] {
  const out: (number | null)[] = [];
  let answering = false;
  for (const m of messages) {
    if (m.role === 'tool' || m.role === 'system') continue;
    if (m.role === 'user') {
      out.push(parse(m.at));
      answering = false;
      continue;
    }
    const at = parse(m.at);
    if (!answering) {
      out.push(at);
      answering = true;
    } else if (at != null && m.content) {
      out[out.length - 1] = at;
    }
  }
  if (meta && out.length) {
    if (out[0] == null) out[0] = parse(meta.created);
    const last = out.length - 1;
    const lastIsAnswer =
      messages.filter((m) => m.role === 'user' || m.role === 'assistant').at(-1)?.role === 'assistant';
    if (last > 0 && lastIsAnswer && out[last] == null) out[last] = parse(meta.updated);
  }
  return out;
}

function parse(iso?: string): number | null {
  if (!iso) return null;
  const t = Date.parse(iso);
  return Number.isNaN(t) ? null : t;
}
