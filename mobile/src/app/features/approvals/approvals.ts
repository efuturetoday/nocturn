import { ChangeDetectionStrategy, Component, computed, effect, inject, untracked } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { NavigationEnd, Router } from '@angular/router';
import { IonModal } from '@ionic/angular/standalone';
import { filter, map } from 'rxjs';
import { ApprovalService, type Ask } from '../../core/services/approval.service';
import { ChatListService } from '../../core/services/chat-list.service';
import { ConnectionService } from '../../core/services/connection.service';
import { KeyboardService } from '../../core/services/keyboard.service';
import { McpService } from '../../core/services/mcp.service';
import { VoiceService } from '../voice/voice.service';
import { ApprovalSheet } from './approval-sheet';
import { toolLabel, whoAsks, type ChatName, type Who } from './words';

/**
 * The approval sheet over whatever is open (proposal section 4, "Approvals"; mock 07). Mounted once
 * in the app root, it replaces the old blocking overlay.
 *
 * Whether it is up is a pure function of the state: `ApprovalService.queue` (what waits and was not
 * put aside), less the spoken session's own question while that session runs — the voice screen
 * asks that one on itself. One question at a time, "1 of 2" when more wait, with keys to page between
 * them; answering one shows the next, the last closes the sheet.
 *
 * It closes only by being emptied: answering, Later (which puts the questions aside, into the
 * Inbox), or another device answering. A swipe or a tap on the scrim cannot close it (`canDismiss`).
 * A question put aside comes back by itself only when the chat that asks is opened; otherwise from
 * the Inbox, a chat's WAIT line or a push.
 */
@Component({
  selector: 'app-approvals',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [IonModal, ApprovalSheet],
  template: `
    <ion-modal
      class="n-approval-sheet"
      [isOpen]="open()"
      [canDismiss]="canDismiss"
      [handle]="false"
      [breakpoints]="[0, 1]"
      [initialBreakpoint]="1"
      [backdropDismiss]="false"
      cssClass="n-sheet"
      (didDismiss)="dismissed()"
    >
      <ng-template>
        <div class="ion-page sheet-page">
          <div class="scroll">
            @for (a of current(); track a.id) {
              <app-approval-sheet
                [ask]="a"
                [index]="index()"
                [total]="visible().length"
                [holder]="holder(a)"
                [tool]="tool(a)"
                [offline]="!connection.connected()"
                (answer)="answer(a, $event)"
                (later)="approvals.later()"
                (page)="page($event)"
              />
            }
          </div>
        </div>
      </ng-template>
    </ion-modal>
  `,
  styleUrl: './approvals.scss',
})
export class ApprovalsComponent {
  protected readonly approvals = inject(ApprovalService);
  protected readonly connection = inject(ConnectionService);
  private readonly voice = inject(VoiceService);
  private readonly chatList = inject(ChatListService);
  private readonly mcp = inject(McpService);
  private readonly keyboard = inject(KeyboardService);
  private readonly router = inject(Router);

  /** What the sheet shows: the queue, without the voice's question while the voice screen asks it. */
  protected readonly visible = computed(() => {
    const spoken = this.voice.active() ? this.voice.ask()?.id : undefined;
    return this.approvals.queue().filter((a) => a.id !== spoken);
  });
  protected readonly open = computed(() => this.visible().length > 0);

  /** The question on the sheet, as a list of none or one so the sheet is remade per question. While
      the sheet slides away after its last question, that question stays drawn (answering it again
      does nothing: `answer` checks it still waits). */
  protected readonly current = computed<Ask[]>(() => {
    const v = this.visible();
    const at = v.find((a) => a.id === this.approvals.focus()) ?? v[0];
    if (at) this.last = at;
    return this.last ? [this.last] : [];
  });
  private last: Ask | null = null;
  protected readonly index = computed(() => {
    const c = this.current()[0];
    return c ? this.visible().indexOf(c) + 1 : 0;
  });

  /** Closes only once nothing is left on it. */
  protected readonly canDismiss = async (): Promise<boolean> => this.visible().length === 0;

  private readonly url = toSignal(
    this.router.events.pipe(
      filter((e): e is NavigationEnd => e instanceof NavigationEnd),
      map((e) => e.urlAfterRedirects),
    ),
    { initialValue: this.router.url },
  );

  private readonly chatName: ChatName = (id) => {
    const c = this.chatList.chats().find((x) => x.id === id);
    if (!c) return undefined;
    return { name: c.name || 'Untitled', agent: c.source === 'agent' ? c.agent || c.name : undefined };
  };

  constructor() {
    // An ARRIVING question puts the keyboard away: the sheet sits at the bottom of the screen, where
    // an open keyboard and the composer riding on it would cover it. Only on the empty→non-empty
    // edge, so a second question joining does not fight a keyboard brought back up on purpose.
    let was = false;
    effect(() => {
      const now = this.open();
      if (now && !was) untracked(() => this.keyboard.dismiss());
      was = now;
    });

    // The chat on screen brings its own questions back, put aside or not.
    effect(() => {
      const id = /^\/app\/chat\/([^/?#]+)/.exec(this.url())?.[1];
      if (id) untracked(() => this.approvals.reviewChat(decodeURIComponent(id)));
    });
  }

  protected holder(a: Ask): Who {
    return whoAsks(a.holder, a.chatId, this.chatName);
  }

  protected tool(a: Ask): string {
    return toolLabel(
      a.tool,
      this.mcp.servers().map((s) => s.name),
    );
  }

  /** The question before or after the one shown, in the queue's order. */
  protected page(step: -1 | 1): void {
    const to = this.visible()[this.index() - 1 + step];
    if (to) this.approvals.show(to.id);
  }

  protected answer(a: Ask, option: string): void {
    if (this.visible().some((v) => v.id === a.id)) this.approvals.resolve(a.id, option);
  }

  /** Ionic closed the sheet for a reason of its own while questions remain: count it as Later, so the
      state never says the sheet is up while it is not. */
  protected dismissed(): void {
    this.last = null;
    if (this.visible().length) this.approvals.later();
  }
}
