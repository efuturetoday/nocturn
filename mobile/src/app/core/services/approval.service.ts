import { Injectable, inject, signal, computed } from '@angular/core';
import { ConnectionService } from './connection.service';
import type { ApprovalRequest, ServerEvent } from '../protocol/nocturn-protocol';
import type { PendingApproval } from './chat-view';

/** An open approval with everything the sheet shows of it. `at` is when this device first saw it. */
export interface Ask extends PendingApproval {
  ws?: string;
  holder?: string;
  secret?: string;
  /** The model's words about the call's arguments: data, never part of the question. */
  args?: string;
  /** What the call is estimated to cost, in US dollars, from the owner's price: the daemon's figure. */
  cost?: number;
  locked?: boolean;
  expiresAt?: string;
  at: number;
}

/** An approval that closed without this device answering it: answered on another device, refused
    for want of an answer, or dropped with its turn. Kept for this session's Recent. */
export interface ClosedElsewhere {
  ask: Ask;
  at: number;
}

/**
 * ApprovalService owns the app-wide out-of-band approval state. An `approval.request` carries NO chat
 * id at the source (the broker sits below the chat layer) — it is inherently global, so it lives here
 * and NOT on any per-chat service that chat navigation would reset. The daemon re-presents every open
 * approval on each (re)connect and on `presence.set active=true`, so the reducer dedupes by id.
 *
 * Besides the questions it keeps what the sheet needs to be put aside and brought back
 * (`features/approvals/approvals.ts` presents it):
 *
 * - `later()` puts every question on the sheet aside. They stay pending, in the Inbox and in its
 *   count, and the turn stays parked; only the sheet goes.
 * - `review(id)` brings the sheet back at one question (an Inbox row, a push), `reviewChat(id)` at
 *   the questions of one chat (its WAIT line, opening it).
 * - A question that arrives after Later opens the sheet again: it was never put aside.
 * - A question shown again (`again`: the app opened or reconnected while it was open) arrives aside:
 *   the sheet interrupts only for what is asked now.
 *
 * `queue` is what the sheet shows: what waits and was not put aside, in arrival order.
 */
@Injectable({ providedIn: 'root' })
export class ApprovalService {
  private readonly conn = inject(ConnectionService);

  private readonly _pending = signal<Ask[]>([]);
  /** Every open approval, in arrival order (the daemon allows several concurrently). */
  readonly pending = this._pending.asReadonly();

  /** True while any approval awaits an answer. */
  readonly has = computed(() => this._pending().length > 0);

  /** The tool-call frames of all open approvals — lets a tool frame show "needs approval" and freeze
   * its timer (the parked branch) without knowing which specific approval named it. */
  readonly frames = computed(() => {
    const out = new Set<number>();
    for (const p of this._pending()) if (p.frame != null) out.add(p.frame);
    return out;
  });

  /** The frames of the open approvals raised in one chat. A frame is a number per conversation, so
      the same number in another chat is another call: a line waits only on its own chat's approval
      (an approval that names no chat counts for every one). Reactive inside a computed. */
  framesIn(chatId: string | null | undefined): ReadonlySet<number> {
    const out = new Set<number>();
    for (const p of this._pending()) {
      if (p.frame != null && (!p.chatId || !chatId || p.chatId === chatId)) out.add(p.frame);
    }
    return out;
  }

  private readonly _aside = signal<ReadonlySet<string>>(new Set());
  /** The questions put aside with Later. */
  readonly aside = this._aside.asReadonly();

  private readonly _focus = signal<string | null>(null);
  /** The question the sheet opens at, when it is in the queue; otherwise the first. */
  readonly focus = this._focus.asReadonly();

  /** What the sheet shows: what waits and was not put aside. */
  readonly queue = computed(() => this._pending().filter((p) => !this._aside().has(p.id)));

  /** The ids this device answered, so a close it did not cause is told apart. */
  private readonly answeredHere = new Set<string>();

  private readonly _closedElsewhere = signal<ClosedElsewhere[]>([]);
  /** Questions that closed while this device had them open but did not answer them, newest first. */
  readonly closedElsewhere = this._closedElsewhere.asReadonly();

  constructor() {
    this.conn.onEvent((e) => this.reduce(e));
  }

  /** The open approval with this id. */
  find(id: string): Ask | undefined {
    return this._pending().find((p) => p.id === id);
  }

  /** Whether this device answered the approval with this id. */
  answered(id: string): boolean {
    return this.answeredHere.has(id);
  }

  /** Answer an approval by id with the id of the option chosen, or DENY_OPTION to refuse. The daemon
   * refuses anything it did not offer, so we never mint an option of our own. Optimistically drop it
   * locally; the daemon's approval.resolved broadcast confirms (and covers another device answering). */
  resolve(id: string, option: string): void {
    this.answeredHere.add(id);
    this.conn.send({ cmd: 'approval.resolve', id, option });
    this.drop(id);
  }

  /** Put the questions on the sheet aside: they keep waiting in the Inbox, the sheet goes. */
  later(): void {
    const ids = this.queue().map((p) => p.id);
    if (!ids.length) return;
    this._aside.update((s) => new Set([...s, ...ids]));
    this._focus.set(null);
  }

  /** Turn the sheet to this question, when it is on the sheet (paging between what waits). */
  show(id: string): void {
    if (this.queue().some((p) => p.id === id)) this._focus.set(id);
  }

  /**
   * Bring the sheet back, at this question when it waits (the others that wait come with it, so the
   * pager counts them). Without an id, at the first. Returns whether there was anything to show.
   */
  review(id?: string): boolean {
    if (!this._pending().length) return false;
    this._aside.set(new Set());
    this._focus.set(id && this.find(id) ? id : null);
    return true;
  }

  /** Bring the sheet back for the questions of one chat: its WAIT line, or the chat coming on screen. */
  reviewChat(chatId: string): boolean {
    const mine = (p: Ask) => p.chatId === chatId || p.holder === `chat:${chatId}`;
    const first = this._pending().find(mine);
    if (!first) return false;
    this._aside.update((s) => {
      const next = new Set(s);
      for (const p of this._pending()) if (mine(p)) next.delete(p.id);
      return next;
    });
    this._focus.set(first.id);
    return true;
  }

  private drop(id: string): void {
    this._pending.update((ps) => ps.filter((p) => p.id !== id));
    if (this._aside().has(id)) {
      this._aside.update((s) => {
        const next = new Set(s);
        next.delete(id);
        return next;
      });
    }
    if (this._focus() === id) this._focus.set(null);
  }

  private reduce(e: ServerEvent): void {
    switch (e.type) {
      case 'approval.request':
        // Dedupe by id: a fresh connection / foreground re-presents all open approvals.
        if (this.find(e.id)) return;
        this._pending.update((ps) => [...ps, toAsk(e, Date.now())]);
        // Shown again, not asked now (the app opened, a reconnect): it waits aside, in the Inbox and
        // its count, until the person looks (a push tapped, an Inbox row, its chat). Only a question
        // asked now opens the sheet by itself.
        if (e.again) this._aside.update((s) => new Set([...s, e.id]));
        break;

      case 'approval.resolved': {
        const ask = this.find(e.id);
        if (!ask) return;
        if (!this.answeredHere.has(e.id)) {
          this._closedElsewhere.update((c) => [{ ask, at: Date.now() }, ...c]);
        }
        this.drop(e.id);
        break;
      }
    }
  }
}

function toAsk(e: ApprovalRequest, at: number): Ask {
  return {
    id: e.id,
    ws: e.ws,
    frame: e.frame,
    chatId: e.chatId,
    holder: e.holder,
    tool: e.tool,
    kind: e.kind,
    target: e.target,
    secret: e.secret,
    args: e.args,
    cost: e.cost,
    locked: e.locked,
    expiresAt: e.expiresAt,
    options: e.options,
    at,
  };
}
