import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  input,
  signal,
  untracked,
} from '@angular/core';
import { NavController } from '@ionic/angular/standalone';
import { IonContent } from '@ionic/angular/standalone';
import { ApprovalService, type Ask } from '../../core/services/approval.service';
import { ConnectionService } from '../../core/services/connection.service';
import { NotificationService } from '../../core/services/notification.service';
import { NEWEST_WAITING } from '../../core/services/push.service';
import { NButton, NPageBody, NPageHeader, NState, serverName } from '../../shared/ui';

/** How long after connecting a question may take to be presented before it counts as gone. The
    daemon re-presents every open question right after the socket opens. */
const GRACE_MS = 2500;

/** Where a deep link stands: waiting for the socket or the question, or the question is gone. */
export type Landing = 'connecting' | 'looking' | 'gone';

/**
 * Where a push lands (mock 09): `/app/inbox/:id`, the id an approval's or an inbox item's, or
 * `waiting` for the newest question when the push named none.
 *
 * Until the socket is up and the question is presented, the page says it is connecting, with the
 * question's text from the push (`?q=`) greyed underneath, so the owner sees what is coming. Once the
 * question is there the sheet opens at it, over the Inbox. If it is not there any more (answered on
 * another device, or it ran out), the page says so and leads to the Inbox.
 */
@Component({
  selector: 'app-inbox-item',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [IonContent, NButton, NPageBody, NPageHeader, NState],
  template: `
    <n-page-header heading="Inbox" back="/app/inbox" [sub]="server()" />
    <ion-content>
      <n-page-body>
        <div class="stage">
        @if (phase() === 'gone') {
          <n-state kind="empty" title="No longer waiting" [text]="goneText()" />
          <button n-button block type="button" (click)="toInbox()">Open the inbox</button>
        } @else {
          <div class="landing" role="status">
            <p class="cap">
              {{ phase() === 'connecting' ? 'Connecting to ' + server() + '…' : 'Fetching the question…' }}
            </p>
            <n-state kind="loading" [rows]="1" />
            @if (q()) {
              <p class="q">{{ q() }}</p>
            }
          </div>
        }
        </div>
      </n-page-body>
    </ion-content>
  `,
  styleUrl: './inbox-item.page.scss',
  host: { class: 'ion-page' },
})
export class InboxItemPage {
  /** From the route: an approval id, an inbox item id, or `waiting`. */
  readonly id = input<string>();
  /** From the query: the push's text, shown until the question itself is there. */
  readonly q = input<string>();

  private readonly approvals = inject(ApprovalService);
  private readonly inbox = inject(NotificationService);
  private readonly conn = inject(ConnectionService);
  private readonly nav = inject(NavController);

  protected readonly server = computed(() => serverName(this.conn.currentUrl()));

  /** Connected for long enough that every open question has been presented. */
  private readonly settled = signal(false);

  /** The question the link names, once this device holds it. */
  protected readonly ask = computed<Ask | undefined>(() => {
    const id = this.id();
    const pending = this.approvals.pending();
    if (!id) return undefined;
    if (id === NEWEST_WAITING) return pending.at(-1);
    const direct = pending.find((p) => p.id === id);
    if (direct) return direct;
    const item = (this.inbox.items() ?? []).find((i) => i.id === id);
    const approvalId = item?.kind === 'approval' ? item.detail.approvalId : undefined;
    return approvalId ? pending.find((p) => p.id === approvalId) : undefined;
  });

  protected readonly phase = computed<Landing>(() => {
    if (!this.conn.connected()) return 'connecting';
    if (this.ask()) return 'looking';
    return this.settled() ? 'gone' : 'looking';
  });

  /** Why it is gone, when this device saw it close. */
  protected readonly goneText = computed(() => {
    const id = this.id();
    const seen = this.approvals.closedElsewhere().find((c) => c.ask.id === id);
    if (seen) return 'It was answered on another device. The inbox has what was decided.';
    return 'It was answered on another device, or no answer came in time. The inbox has what was decided.';
  });

  constructor() {
    let timer: ReturnType<typeof setTimeout> | undefined;
    effect(() => {
      const up = this.conn.connected();
      untracked(() => {
        clearTimeout(timer);
        this.settled.set(false);
        if (up) timer = setTimeout(() => this.settled.set(true), GRACE_MS);
      });
    });
    inject(DestroyRef).onDestroy(() => clearTimeout(timer));

    // The question is here: open the sheet at it, over the Inbox.
    effect(() => {
      const a = this.ask();
      if (!a) return;
      untracked(() => {
        this.approvals.review(a.id);
        void this.nav.navigateRoot('/app/inbox', { replaceUrl: true, animated: false });
      });
    });
  }

  protected toInbox(): void {
    void this.nav.navigateRoot('/app/inbox', { replaceUrl: true });
  }
}
