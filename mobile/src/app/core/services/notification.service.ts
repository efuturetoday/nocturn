import { Injectable, computed, effect, inject, signal, untracked } from '@angular/core';
import { ToastController } from '@ionic/angular/standalone';
import { ConnectionService } from './connection.service';
import { WorkspaceService } from './workspace.service';
import { ChatListService } from './chat-list.service';
import type { InboxEntry, Notification, ServerEvent } from '../protocol/nocturn-protocol';
import { Navigator } from '../navigation/navigator';

/** How long a list may stay unanswered before the Inbox says it could not be loaded. */
const STALL_MS = 8000;
/** Approvals arrive and close in bursts (parallel calls of one turn); one list after them is enough. */
const SETTLE_MS = 250;

/** Where the Inbox stands: not asked yet, asked, answered, or failed with the daemon's words. */
export type InboxState = 'idle' | 'loading' | 'ready' | 'error';

/**
 * NotificationService is the Inbox's store and the in-app end of a proactive message.
 *
 * **The Inbox.** `notification.list` is a workspace's inbox: waiting approvals and devices asking to
 * join on top, then what happened (finished runs, fired reminders, notices, ended approvals), with a
 * read state every device shares (internal/serve/notification.go). The daemon announces any change
 * with `notification.changed` and carries no payload, so the list is asked for again; it is also
 * asked for on connecting, on switching workspace, and after approvals arrive or close (the broker's
 * own change reaches the inbox a moment later, and an older daemon may not announce it at all). Item
 * ids are opaque and only ever handed back to `notification.markRead`.
 *
 * **The in-app message.** A work item whose time came (or a draft to review), or a `notify` call, also arrives over the live
 * connection while the app is open (the OS buries a push for a foregrounded app). It shows a toast
 * with "Open" for the chat it came from; the Inbox keeps it for later. `openTarget` is also what a
 * push tap routes through, so both land in the same place.
 */
@Injectable({ providedIn: 'root' })
export class NotificationService {
  private readonly conn = inject(ConnectionService);
  private readonly workspaces = inject(WorkspaceService);
  private readonly chatList = inject(ChatListService);
  private readonly navigator = inject(Navigator);
  private readonly toasts = inject(ToastController);

  private readonly _items = signal<InboxEntry[] | null>(null);
  /** The active workspace's inbox, newest first with what waits on top; null until it first arrives. */
  readonly items = this._items.asReadonly();

  private readonly _unread = signal<number | null>(null);
  /** What a badge shows: the items not read, waiting ones included (the daemon counts). */
  readonly unread = this._unread.asReadonly();

  private readonly _state = signal<InboxState>('idle');
  readonly state = this._state.asReadonly();

  private readonly _error = signal<string | null>(null);
  /** Why the inbox could not be listed, in the daemon's words or ours. */
  readonly error = this._error.asReadonly();

  /** The items that wait for an answer, and those that do not. */
  readonly waiting = computed(() => (this._items() ?? []).filter((i) => i.waiting));
  readonly rest = computed(() => (this._items() ?? []).filter((i) => !i.waiting));

  private stall?: ReturnType<typeof setTimeout>;
  private settle?: ReturnType<typeof setTimeout>;
  /** The workspace the list in hand belongs to. */
  private listed: string | null = null;

  constructor() {
    this.conn.onEvent((e) => this.reduce(e));

    // Connecting, and switching workspace, start the list over.
    effect(() => {
      const ws = this.workspaces.active();
      const up = this.conn.connected();
      untracked(() => {
        if (ws !== this.listed) {
          this._items.set(null);
          this._unread.set(null);
        }
        if (ws && up) this.list();
      });
    });
  }

  /** Ask for the active workspace's inbox. */
  list(): void {
    const ws = this.workspaces.active();
    if (!ws || !this.conn.connected()) return;
    if (this._state() !== 'ready' || this.listed !== ws) this._state.set('loading');
    this._error.set(null);
    clearTimeout(this.stall);
    this.stall = setTimeout(() => {
      if (this._state() === 'loading') this.fail('No answer from the server.');
    }, STALL_MS);
    this.conn.send({ cmd: 'notification.list', ws });
  }

  /** Mark these items read (their ids as the list gave them). What waits is never marked. */
  markRead(ids: readonly string[]): void {
    const ws = this.workspaces.active();
    const unread = ids.filter((id) => this._items()?.some((i) => i.id === id && !i.read && !i.waiting));
    if (!ws || !unread.length) return;
    this.conn.send({ cmd: 'notification.markRead', ws, ids: unread });
    this.optimistic((i) => unread.includes(i.id));
  }

  /** Mark everything read that can be. */
  markAllRead(): void {
    const ws = this.workspaces.active();
    if (!ws) return;
    this.conn.send({ cmd: 'notification.markRead', ws, all: true });
    this.optimistic(() => true);
  }

  /**
   * Open what a notification points at: its workspace, and the chat it came from when there is one.
   * Used by the in-app toast, an Inbox row and a push tap.
   */
  async openTarget(ws: string, chatId?: string, itemId?: string): Promise<void> {
    // The notification may come from a workspace the app isn't scoped to; switching first means the
    // chat we open is resolved against the right one.
    if (ws && ws !== this.workspaces.active()) await this.workspaces.setActive(ws);
    // A work item's notice (its time came, a draft to review) opens the item, with its conversation.
    if (itemId) {
      await this.navigator.open(['/app/work', itemId]);
      return;
    }
    if (!chatId) return;
    // Route by the chat's kind so an agent run opens its own detail (AgentRunService) and a user chat
    // the chat detail. Source comes from the live list (a fired run is there via chat.activity);
    // default to a user chat if it's not listed yet. ChatPage opens it from the route.
    const source = this.chatList.chats().find((c) => c.id === chatId)?.source;
    await this.navigator.open(source === 'agent' ? ['/app/automations', 'run', chatId] : ['/app/chat', chatId]);
  }

  /** Read locally what was just marked, so the row and the badge change before the daemon answers. */
  private optimistic(which: (i: InboxEntry) => boolean): void {
    const items = this._items();
    if (!items) return;
    const next = items.map((i) => (!i.read && !i.waiting && which(i) ? { ...i, read: true } : i));
    this._items.set(next);
    this._unread.set(next.filter((i) => !i.read).length);
  }

  private reduce(e: ServerEvent): void {
    const ws = this.workspaces.active();
    switch (e.type) {
      case 'notification.list':
        if (e.ws !== ws) return;
        clearTimeout(this.stall);
        this.listed = e.ws;
        this._items.set(e.items);
        this._unread.set(e.unread);
        this._state.set('ready');
        this._error.set(null);
        return;
      case 'notification.changed':
        if (e.ws === ws) this.list();
        return;
      case 'approval.request':
      case 'approval.resolved':
      case 'join.list':
        this.soon();
        return;
      case 'notification':
        void this.present(e);
        return;
      case 'error':
        // The daemon names the command that failed ("notification.list: …"), or refuses the device.
        if (this._state() === 'loading' && /notification|inbox/i.test(e.text)) this.fail(e.text);
        return;
    }
  }

  private soon(): void {
    if (!this._items()) return;
    clearTimeout(this.settle);
    this.settle = setTimeout(() => this.list(), SETTLE_MS);
  }

  private fail(text: string): void {
    clearTimeout(this.stall);
    this._state.set('error');
    this._error.set(text);
  }

  private async present(n: Notification): Promise<void> {
    // The daemon also sends kind "work" (a draft to review), which the generated union lacks.
    const kind = n.kind as string;
    const toast = await this.toasts.create({
      header: n.title || (kind === 'remind' ? 'Reminder' : kind === 'work' ? 'Work' : 'Nocturn'),
      message: n.message,
      // Long enough to read a sentence, not sticky: the Inbox keeps it, and the push carries the
      // same text to the notification centre.
      duration: 6000,
      position: 'top',
      cssClass: 'n-overlay',
      buttons:
        n.itemId || n.chatId
          ? [{ text: 'Open', handler: () => void this.openTarget(n.ws, n.chatId, n.itemId) }]
          : [{ text: 'Dismiss', role: 'cancel' }],
    });
    await toast.present();
  }
}
