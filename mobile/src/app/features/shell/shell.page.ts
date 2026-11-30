import { Component, ChangeDetectionStrategy, inject, effect, computed, signal, viewChild } from '@angular/core';
import {
  NavigationStart,
  NavigationEnd,
  Router,
  type Event as RouterEvent,
  RouterLink,
  RouterLinkActive,
} from '@angular/router';
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
import { filter, map, type Observable } from 'rxjs';
import {
  IonSplitPane,
  MenuController,
  IonMenu,
  IonMenuToggle,
  IonRouterOutlet,
  IonContent,
  IonModal,
  NavController,
  IonRouterLinkWithHref,
} from '@ionic/angular/standalone';
import {
  LucideChevronsUpDown,
  LucideInbox,
  LucideListChecks,
  LucidePuzzle,
  LucideSettings,
  LucideShieldCheck,
  LucideSquarePen,
  LucideWorkflow,
} from '@lucide/angular';
import { MENU_EDGE, NLed, NOptions, NRow, NSearch, NSheet, NSectionHead, NState, type Choice } from '../../shared/ui';
import { ChatListService } from '../../core/services/chat-list.service';
import { ApprovalService } from '../../core/services/approval.service';
import { ConnectionService } from '../../core/services/connection.service';
import { NotificationService } from '../../core/services/notification.service';
import { WidgetService } from '../../core/services/widget.service';
import { WorkService } from '../../core/services/work.service';
import { WorkspaceService } from '../../core/services/workspace.service';
import { chatToHero } from '../../shared/hero-transition';
import { chatWhen, searchChats, userChats } from './chat-groups';
import { nowTick } from '../../shared/time/now';
import { serverName } from '../../shared/ui';
import type { Chat } from '../../core/protocol/nocturn-protocol';
import { Navigator } from '../../core/navigation/navigator';

/**
 * Every navigation closes the drawer when it is open, and the sheet opened from it: the one place, so
 * a link in the menu, in a sheet over it or anything else the drawer starts needs no close of its own.
 */
export function closeDrawerOnNavigation(
  events: Observable<RouterEvent>,
  menu: { isOpen(id: string): Promise<boolean>; close(id: string): Promise<boolean> },
  closeSheet: () => void,
): Observable<unknown> {
  return events.pipe(
    filter((e) => e instanceof NavigationStart),
    map(() => {
      closeSheet();
      void menu.isOpen('main').then((open) => (open ? menu.close('main') : false));
    }),
  );
}

/**
 * The app shell: the drawer plus the outlet every page routes into (proposal.md, section 2).
 *
 * The drawer is Ionic's ion-menu in an ion-split-pane, pinned from `lg` up (the split pane's own
 * breakpoint, and the menu button hides itself there). Top: the workspace switcher, which scopes
 * everything under it. Then the five destinations, the chat search and the chats by day, and
 * Settings with the server's state at the foot.
 *
 * One screen edge, two gestures: at the root of the stack the drawer owns it; on a page with a page
 * beneath (whatever page it is: a chat opened from the Inbox too) the outlet's swipe-back does and
 * the drawer's swipe is off. The drawer's destinations and its chats start a new stack
 * (core/navigation/navigator.ts). The drawer's edge is the one a pager leaves alone
 * (`MENU_EDGE`), so a drag across tab panes never opens it as well.
 */
@Component({
  selector: 'app-shell',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    NSearch,
    RouterLink,
    RouterLinkActive,
    IonRouterLinkWithHref,
    IonSplitPane,
    IonMenu,
    IonMenuToggle,
    IonRouterOutlet,
    IonContent,
    IonModal,
    NLed,
    NOptions,
    NRow,
    NSheet,
    NSectionHead,
    NState,
    LucideChevronsUpDown,
    LucideInbox,
    LucideListChecks,
    LucidePuzzle,
    LucideSettings,
    LucideShieldCheck,
    LucideSquarePen,
    LucideWorkflow,
  ],
  template: `
    <ion-split-pane contentId="main" when="lg">
      <ion-menu
        contentId="main"
        menuId="main"
        side="start"
        type="overlay"
        [swipeGesture]="root()"
        [maxEdgeStart]="menuEdge"
      >
        <!-- The drawer scrolls as one above its footer: the workspace and the destinations go up
             and away as the chats come, the search sticks at the top once it gets there, and the
             footer (Settings, the server) stays on the bottom edge. -->
        <ion-content [scrollY]="false">
          <div class="drawer">
            <div class="scroll">
            <button type="button" class="ws" aria-label="Switch workspace" (click)="switching.set(true)">
              <span class="m">
                <b>{{ workspaces.activeTitle() || 'Workspace' }}</b>
                <span class="cap">{{ others() }}</span>
              </span>
              <svg lucideChevronsUpDown [size]="14" aria-hidden="true" />
            </button>

            <nav class="dnav" aria-label="Destinations">
              <ion-menu-toggle [autoHide]="false">
                <button type="button" class="dest new" (click)="newChat()"><svg lucideSquarePen class="ico" [size]="20" aria-hidden="true" /><span>New chat</span></button>
              </ion-menu-toggle>
              <ion-menu-toggle [autoHide]="false">
                <a class="dest" routerLink="/app/inbox" routerDirection="root" routerLinkActive="on">
                  <svg lucideInbox class="ico" [size]="20" aria-hidden="true" />
                  <span>Inbox</span>
                  @if (inboxCount(); as n) {
                    <span class="n"><n-led state="ask" />{{ n }}</span>
                  }
                </a>
              </ion-menu-toggle>
              <ion-menu-toggle [autoHide]="false">
                <a class="dest" routerLink="/app/work" routerDirection="root" routerLinkActive="on">
                  <svg lucideListChecks class="ico" [size]="20" aria-hidden="true" />
                  <span>Work</span>
                  @if (workCount(); as n) {
                    <span class="n"><n-led state="ask" />{{ n }}</span>
                  }
                </a>
              </ion-menu-toggle>
              <ion-menu-toggle [autoHide]="false">
                <a class="dest" routerLink="/app/automations" routerDirection="root" routerLinkActive="on"><svg lucideWorkflow class="ico" [size]="20" aria-hidden="true" /><span>Automations</span></a>
              </ion-menu-toggle>
              <ion-menu-toggle [autoHide]="false">
                <a class="dest" routerLink="/app/extensions" routerDirection="root" routerLinkActive="on"><svg lucidePuzzle class="ico" [size]="20" aria-hidden="true" /><span>Extensions</span></a>
              </ion-menu-toggle>
              <ion-menu-toggle [autoHide]="false">
                <a class="dest" routerLink="/app/permissions" routerDirection="root" routerLinkActive="on"><svg lucideShieldCheck class="ico" [size]="20" aria-hidden="true" /><span>Permissions</span></a>
              </ion-menu-toggle>
            </nav>

            <!-- The chats' head and a slim search stick at the top once they reach it. -->
            <div class="chats-head">
              <n-section-head label="Chats" />
              <n-search quiet class="search" placeholder="Search" label="Search chats" [(value)]="query" />
            </div>

            <div class="chats">
              @for (c of chats(); track c.id) {
                <ion-menu-toggle [autoHide]="false">
                  <button type="button" class="cr" [class.on]="openId() === c.id" (click)="openChat(c)">
                    <b>
                      <n-led [class.none]="!flag(c)" [state]="flag(c) === 'ask' ? 'ask' : 'text'" />
                      <span class="t">{{ c.name || 'Untitled chat' }}</span>
                      <span class="when">{{ when(c) }}</span>
                    </b>
                    <span class="s" [class.ask]="flag(c) === 'ask'">{{ line(c) }}</span>
                  </button>
                </ion-menu-toggle>
              } @empty {
                @if (query().trim()) {
                  <n-state kind="empty" title="No chats match" text="Nothing in this workspace has that in its name or its first lines." />
                } @else if (connection.connected()) {
                  <n-state kind="empty" title="No chats yet" text="Start one with New chat; it appears here." />
                } @else if (connection.state() === 'disconnected') {
                  <n-state kind="error" title="Chats not loaded." text="There is no connection." (retry)="connection.reconnectNow()" />
                } @else {
                  <n-state kind="loading" [rows]="3" />
                }
              }
            </div>
            </div>

            <ion-menu-toggle [autoHide]="false">
              <a class="foot" routerLink="/app/settings" routerDirection="root" routerLinkActive="on">
                <svg lucideSettings class="ico" [size]="20" aria-hidden="true" />
                <span class="nav-label">Settings</span>
                <span class="srv"><n-led [state]="connection.connected() ? 'allow' : 'off'" />{{ server() }}</span>
              </a>
            </ion-menu-toggle>
          </div>
        </ion-content>
      </ion-menu>

      <ion-router-outlet id="main" [swipeGesture]="!root()" (stackDidChange)="restacked()" />
    </ion-split-pane>

    <ion-modal [isOpen]="switching()" [handle]="false" [breakpoints]="[0, 1]" [initialBreakpoint]="1" cssClass="n-sheet" (didDismiss)="switching.set(false)">
      <ng-template>
        <n-sheet heading="Switch workspace" dismissLabel="Close" (dismiss)="switching.set(false)">
          <div class="ws-list">
            <!-- The current one is chosen in the option list's way (a filled square), not by colour. -->
            <n-options label="Workspace" [options]="wsChoices()" [value]="workspaces.active()" (valueChange)="pick($event)" />
            <n-row nav name="Manage workspaces" (click)="manage()" />
          </div>
        </n-sheet>
      </ng-template>
    </ion-modal>
  `,
  styleUrl: './shell.page.scss',
})
export class ShellPage {
  protected readonly chatList = inject(ChatListService);
  protected readonly workspaces = inject(WorkspaceService);
  protected readonly connection = inject(ConnectionService);
  private readonly approvals = inject(ApprovalService);
  private readonly inbox = inject(NotificationService);
  private readonly work = inject(WorkService);
  private readonly widgets = inject(WidgetService);
  private readonly router = inject(Router);
  private readonly navigator = inject(Navigator);
  private readonly nav = inject(NavController);
  private readonly menu = inject(MenuController);

  protected readonly switching = signal(false);
  protected readonly query = signal('');

  private readonly url = toSignal(
    this.router.events.pipe(
      filter((e): e is NavigationEnd => e instanceof NavigationEnd),
      map((e) => e.urlAfterRedirects),
    ),
    { initialValue: this.router.url },
  );
  private readonly outlet = viewChild.required(IonRouterOutlet);
  /** At the root of the stack: nothing beneath to go back to. */
  protected readonly root = signal(true);
  protected readonly menuEdge = MENU_EDGE;
  protected readonly openId = computed(() => /^\/app\/chat\/([^/?#]+)/.exec(this.url())?.[1] ?? null);

  /** Every chat, newest first, as the search leaves them: one list under one head, each with its
      time at the end (no day groups). */
  protected readonly chats = computed(() => searchChats(userChats(this.chatList.chats()), this.query()));
  private readonly now = nowTick();
  protected when(c: Chat): string {
    return chatWhen(c.updated, this.now());
  }

  /** The Inbox's unread count as the daemon counts it (what waits included); before the first list
      arrives, the questions this device holds. A watch whose request waits is no inbox entry of the
      daemon's, so it is added: the Inbox lists it among what needs an answer. */
  protected readonly inboxCount = computed(
    () => (this.inbox.unread() ?? this.approvals.pending().length) + this.widgets.pendingWatches().length,
  );

  /** What waits on the owner in Work: the drafts to review and the questions. */
  protected readonly workCount = computed(() => this.work.waiting().length);

  protected readonly others = computed(() => {
    const n = Math.max(0, this.workspaces.workspaces().length - 1);
    return n ? `Workspace · ${n} other${n === 1 ? '' : 's'}` : 'Workspace';
  });
  protected readonly server = computed(() => serverName(this.connection.currentUrl()));

  constructor() {
    closeDrawerOnNavigation(this.router.events, this.menu, () => this.switching.set(false))
      .pipe(takeUntilDestroyed())
      .subscribe();
    // The shell outlives every page, so this is the one place the list is asked for when the
    // active workspace resolves or changes.
    effect(() => {
      if (this.workspaces.active()) this.chatList.listChats();
    });
  }

  /** `ask` when the chat waits for an approval, `unread` for new activity, else none. */
  protected flag(c: Chat): 'ask' | 'unread' | null {
    if (this.waiting(c)) return 'ask';
    return this.chatList.unreadIds().has(c.id) ? 'unread' : null;
  }

  private waiting(c: Chat): boolean {
    return this.chatList.approvalWaiting().has(c.id) || this.approvals.pending().some((p) => p.chatId === c.id);
  }

  /** A state line instead of the preview when the chat has one. */
  protected line(c: Chat): string {
    return this.waiting(c) ? 'Waiting for your approval' : c.preview || 'No messages yet';
  }

  /** Same reversed camera move the chat's own plus button plays. */
  protected restacked(): void {
    this.root.set(!this.outlet().canGoBack());
  }

  protected newChat(): void {
    void this.nav.navigateBack(['/app/chat'], { animation: chatToHero });
  }

  protected openChat(c: Chat): void {
    (document.activeElement as HTMLElement | null)?.blur();
    void this.navigator.root(['/app/chat', c.id]);
  }

  /** The workspaces as options: the title, and the name under it only where the two differ. */
  protected readonly wsChoices = computed<Choice[]>(() =>
    this.workspaces.workspaces().map((w) => ({
      value: w.name,
      label: w.title || w.name,
      ident: !w.title || w.title === w.name,
      ...(w.title && w.title !== w.name ? { sub: w.name } : {}),
    })),
  );

  protected pick(name: string | null): void {
    if (!name) return;
    void this.workspaces.setActive(name);
    this.switching.set(false);
  }

  protected manage(): void {
    this.switching.set(false);
    void this.navigator.root('/app/settings/workspaces');
  }
}
