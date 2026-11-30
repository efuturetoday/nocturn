import { ChangeDetectionStrategy, Component, DestroyRef, computed, inject, signal } from '@angular/core';
import { IonContent, IonRefresher, IonRefresherContent } from '@ionic/angular/standalone';
import { ApprovalService } from '../../core/services/approval.service';
import { AuthService } from '../../core/services/auth.service';
import { ChatListService } from '../../core/services/chat-list.service';
import { NotificationService } from '../../core/services/notification.service';
import { WidgetService } from '../../core/services/widget.service';
import { WorkService } from '../../core/services/work.service';
import { WorkspaceService } from '../../core/services/workspace.service';
import {
  NButton,
  NLed,
  NPageHeader,
  NPageBody,
  NRow,
  NSectionHead,
  NPager,
  NPane,
  NState,
  NTabs,
  type Choice,
} from '../../shared/ui';
import { WatchReview } from '../../shared/widgets';
import type { ChatName } from '../approvals/words';
import {
  recentSections,
  waitingCount,
  waitingSections,
  type InboxInput,
  type InboxRow,
  type InboxSection,
} from './inbox.model';
import { Navigator } from '../../core/navigation/navigator';

/** How often the ages ("1 min ago") are brought up to date while the page is open. */
const CLOCK_MS = 30_000;

/**
 * The Inbox (mock 08): everything that waits for the owner and what happened, in two segments.
 *
 * - Waiting: the questions with who asks and how long ago, each with REVIEW, which brings the
 *   approval sheet back at it; the watches the assistant made whose request waits, whose REVIEW
 *   opens the request sheet (accept or reject); the devices asking to pair, with the code to read
 *   out; then what is new since the owner last looked.
 * - Recent: finished runs, work items whose time came, notices and the answers given, by day. A question that
 *   closed on another device while this one held it says so.
 *
 * A kind column (appr, pair, run, rem, once …) replaces icons. Tapping a row opens where it came from
 * and marks it read; a section of unread rows offers "Mark read".
 */
@Component({
  selector: 'app-inbox',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    IonContent,
    IonRefresher,
    IonRefresherContent,
    NButton,
    NLed,
    NPageHeader,
    NPageBody,
    NRow,
    NSectionHead,
    NPager,
    NPane,
    NState,
    NTabs,
    WatchReview,
  ],
  templateUrl: './inbox.page.html',
  styleUrl: './inbox.page.scss',
  host: { class: 'ion-page' },
})
export class InboxPage {
  protected readonly inbox = inject(NotificationService);
  private readonly approvals = inject(ApprovalService);
  private readonly auth = inject(AuthService);
  private readonly chatList = inject(ChatListService);
  private readonly widgets = inject(WidgetService);
  private readonly work = inject(WorkService);
  private readonly navigator = inject(Navigator);
  protected readonly ws = inject(WorkspaceService);

  protected readonly tab = signal<string | null>('waiting');
  /** The watch whose request is open in the review sheet. */
  protected readonly reviewing = signal<string | null>(null);
  private readonly now = signal(Date.now());

  private readonly chats: ChatName = (id) => {
    const c = this.chatList.chats().find((x) => x.id === id);
    if (!c) return undefined;
    return { name: c.name || 'Untitled', agent: c.source === 'agent' ? c.agent || c.name : undefined };
  };

  private readonly input = computed<InboxInput>(() => ({
    items: this.inbox.items() ?? [],
    pending: this.approvals.pending(),
    joins: this.auth.joins(),
    closedElsewhere: this.approvals.closedElsewhere(),
    watches: this.widgets.pendingWatches(),
    itemTitle: (id) => this.work.item(id)?.title,
    chats: this.chats,
    now: this.now(),
  }));

  protected readonly waiting = computed<InboxSection[]>(() => waitingSections(this.input()));
  protected readonly recent = computed<InboxSection[]>(() => recentSections(this.input()));

  protected readonly tabs = computed<Choice[]>(() => {
    const n = waitingCount(this.input());
    return [
      { value: 'waiting', label: 'Waiting', count: n || '', countAsk: n > 0 },
      { value: 'recent', label: 'Recent' },
    ];
  });

  /** Nothing listed yet, and nothing in hand to show meanwhile. */
  protected readonly loading = computed(
    () => this.inbox.items() === null && this.inbox.state() !== 'error' && this.approvals.pending().length === 0,
  );
  /** The list failed and there is nothing from before to show instead. */
  protected readonly failed = computed(() => this.inbox.state() === 'error' && this.inbox.items() === null);

  constructor() {
    const id = setInterval(() => this.now.set(Date.now()), CLOCK_MS);
    inject(DestroyRef).onDestroy(() => clearInterval(id));
  }

  protected open(row: InboxRow): void {
    if (row.ids.length && row.unread) this.inbox.markRead(row.ids);
    const a = row.action;
    switch (a.kind) {
      case 'review':
        this.approvals.review(a.approvalId);
        return;
      case 'chat':
        void this.navigator.open(['/app/chat', a.chatId]);
        return;
      case 'run':
        void this.navigator.open(['/app/automations', 'run', a.chatId]);
        return;
      case 'work':
        void this.navigator.open(['/app/work', a.itemId]);
        return;
      case 'watch':
        this.reviewing.set(a.name);
        return;
    }
  }

  protected review(row: InboxRow, ev: Event): void {
    ev.stopPropagation();
    this.open(row);
  }

  protected markRead(s: InboxSection): void {
    const ids = s.rows.filter((r) => r.unread).flatMap((r) => r.ids);
    if (ids.length) this.inbox.markRead(ids);
  }

  protected retry(): void {
    this.inbox.list();
  }

  protected pull(ev: Event): void {
    this.inbox.list();
    void (ev as CustomEvent & { target: { complete(): Promise<void> } }).target.complete();
  }
}
