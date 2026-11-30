import {
  Component,
  ChangeDetectionStrategy,
  inject,
  input,
  effect,
  untracked,
  viewChild,
  computed,
  forwardRef,
} from '@angular/core';
import {
  IonContent,
  IonFooter,
  ActionSheetController,
  NavController,
  type ViewWillEnter,
  type ViewDidEnter,
  type ViewDidLeave,
} from '@ionic/angular/standalone';
import { LucideAudioLines } from '@lucide/angular';
import { ScrollEnd } from '../../shared/conversation/scroll-end';
import { VoiceService } from '../voice/voice.service';
import { chatToHero } from '../../shared/hero-transition';
import { ActivatedRoute } from '@angular/router';
import { ChatService } from '../../core/services/chat.service';
import { AgentRunService } from '../../core/services/agent-run.service';
import { ConversationService } from '../../core/services/conversation.service';
import { ChatListService } from '../../core/services/chat-list.service';
import { WorkspaceService } from '../../core/services/workspace.service';
import type { Image, Source } from '../../core/protocol/nocturn-protocol';
import { ConnectionService } from '../../core/services/connection.service';
import { KeyboardService } from '../../core/services/keyboard.service';
import { ApprovalService } from '../../core/services/approval.service';
import { NKey, NPageBody, NPageHeader, NPlus, NState } from '../../shared/ui';
import { ThreadComponent } from '../../shared/conversation/thread';
import { GrantStripComponent } from './components/grant-strip';
import { FailedTurnComponent } from './components/failed-turn';
import { failedTurn, type Failure } from './transcript/failure';
import { TranscriptMemory } from '../../shared/conversation/transcript-memory';
import { BLOCK_ASK, type BlockAsk } from '../../shared/blocks/ask';
import { ComposerComponent } from '../../shared/composer/composer';
import type { Recording } from '../../shared/composer/recorder';
import { VoiceNoteDraft, VoiceNoteSettings, type SentVoiceNote } from '../../shared/composer/voice-note';
import { PendingAttachments } from '../../shared/media/pending-attachments';
import { ComposerDraft } from '../../shared/media/composer-draft';
import { ModelService } from '../../shared/model/model.service';

@Component({
  selector: 'app-chat',
  changeDetection: ChangeDetectionStrategy.OnPush,
  // The reused page binds to whichever conversation store its route selects (data.kind): user chats
  // → ChatService, agent runs → AgentRunService. Provided as the ConversationService token so children
  // (e.g. tool-frame) resolve the SAME route-correct instance without knowing the kind.
  providers: [
    {
      provide: ConversationService,
      useFactory: (route: ActivatedRoute, user: ChatService, agent: AgentRunService) =>
        route.snapshot.data['kind'] === 'agent' ? agent : user,
      deps: [ActivatedRoute, ChatService, AgentRunService],
    },
    TranscriptMemory,
    PendingAttachments,
    ComposerDraft,
    VoiceNoteDraft,
    // A block's "Ask to change…" writes into this page's composer.
    { provide: BLOCK_ASK, useExisting: forwardRef(() => ChatPage) },
  ],
  imports: [
    FailedTurnComponent,
    IonContent,
    IonFooter,
    NPageHeader,
    NPageBody,
    NKey,
    NState,
    ThreadComponent,
    GrantStripComponent,
    ComposerComponent,
    NPlus,
    ScrollEnd,
    LucideAudioLines,
  ],
  template: `
    <!-- No back button: there is no list page behind this one. The drawer holds the history, so the
         menu button IS the way back — and the plus starts a fresh chat without going through it. -->
    <n-page-header
      [heading]="title()"
      [mono]="readOnly()"
      [sub]="subtitle()"
      [subAction]="readOnly() ? undefined : 'Change the model'"
      [back]="readOnly() ? '/app/automations' : undefined"
      (subTap)="draft.chooseModel()"
    >
      @if (!readOnly()) {
        <ng-container end>
          <button
            n-key
            tone="bare"
            type="button"
            aria-label="Talk live"
            [disabled]="!connection.connected()"
            (click)="goLive()"
          >
            <svg lucideAudioLines [size]="20" />
          </button>
          <button n-key tone="bare" type="button" aria-label="New chat" (click)="newChat()">
            <n-plus />
          </button>
        </ng-container>
      }

      <app-grant-strip [chatId]="id()" />
    </n-page-header>

    <ion-content #content class="chat-content" [scrollEvents]="true" (ionScroll)="onScroll()">
      <n-page-body end="none">
        <div class="thread" #thread>
          @if (convo.messages().length) {
            <app-thread
              [messages]="convo.messages()"
              [chatId]="id() ?? ''"
              [kind]="kind()"
              [ws]="workspaces.active() ?? ''"
              [editable]="canEdit()"
              (menu)="messageMenu($event)"
              (review)="review($event)"
              (edit)="editImage($event.images, $event.ref)"
            >
            @if (failure(); as f) {
              <app-failed-turn
                class="failed-turn"
                [reason]="f.reason"
                [canRetry]="!!f.retry"
                [model]="f.model"
                (retry)="retryFailed(f)"
                (chooseModel)="draft.chooseModel()"
              />
            }
            </app-thread>
          } @else if (memory.failed()) {
            <n-state
              kind="error"
              title="Could not load this chat."
              [text]="'No answer from ' + workspaceName() + '.'"
              (retry)="reload()"
            />
          } @else if (loading()) {
            <n-state kind="loading" [rows]="3" />
          } @else {
            <n-state
              kind="empty"
              [title]="kind() === 'agent' ? 'Nothing yet' : 'No messages yet'"
              [text]="
                kind() === 'agent'
                  ? 'What this run says and does appears here as it happens.'
                  : 'Write below. The answer appears here, with every step it takes.'
              "
            />
          }
        </div>
      </n-page-body>

      <app-scroll-end slot="fixed" [content]="content" [track]="thread" [live]="convo.running()" />
    </ion-content>

    @if (!readOnly()) {
      <ion-footer class="composer-bar ion-no-border">
        <app-composer
          [running]="convo.running()"
          [disabled]="!connection.connected()"
          [attachments]="draft.pending.items()"
          [ready]="draft.ready()"
          [note]="draft.note()"
          [attachBlocked]="!!draft.imagesRefused()"
          [voiceNotes]="draft.voiceNotes()"
          [voiceState]="voiceNote.state()"
          [maxRecordMs]="voiceSettings.maxMs()"
          (send)="send($event)"
          (cancel)="convo.cancel()"
          (attach)="draft.attach()"
          (remove)="draft.pending.remove($event)"
          (retry)="draft.pending.retry($event)"
          (open)="draft.view($event)"
          (voiceNote)="sendVoice($event)"
          (voiceRetry)="retryVoice()"
          (voiceDiscard)="voiceNote.discard()"
        />
      </ion-footer>
    }
  `,
  styleUrl: './chat.page.scss',
})
export class ChatPage implements ViewWillEnter, ViewDidEnter, ViewDidLeave, BlockAsk {
  /** The chat id, bound from the `:id` route param via withComponentInputBinding(). Client-minted, so
      it is set for a fresh chat too (navigated to straight from the ask box). */
  readonly id = input<string>();
  /** The conversation kind, bound from the route's `data.kind` via withComponentInputBinding(). */
  readonly kind = input<Source>('user');
  /** An agent run is read-only: a back button, no composer, no new chat. It follows the kind (the run
      route's `data.kind`), because a run is made by the server and nobody writes into it. */
  protected readonly readOnly = computed(() => this.kind() === 'agent');

  /** The chat's blocks grouped into versions, so each message draws a replaced block as a line. */

  /** A block's "Ask to change…" is offered where the chat is written to. */
  readonly canAsk = computed(() => !this.readOnly());

  /** Start a message in the composer for the person to finish (a block's "Ask to change…"). */
  ask(text: string): void {
    void this.composer()?.insert(text);
  }

  /** A picture of this chat can be changed: the daemon's image model edits, and this chat is written. */
  protected readonly canEdit = computed(() => !this.readOnly() && !!this.models.imageModel()?.edits);

  /** The route-selected active conversation (user chats or agent runs) — the page binds to this. */
  protected readonly convo = inject(ConversationService);
  protected readonly memory = inject(TranscriptMemory);
  // The user-chat service specifically, only for the fresh-chat first-message queue (a user concept;
  // agent runs are server-created and never carry a queued first message).
  private readonly userChat = inject(ChatService);
  private readonly chatList = inject(ChatListService);
  protected readonly workspaces = inject(WorkspaceService);
  protected readonly draft = inject(ComposerDraft);
  protected readonly models = inject(ModelService);
  protected readonly voiceNote = inject(VoiceNoteDraft);
  protected readonly voiceSettings = inject(VoiceNoteSettings);
  protected readonly connection = inject(ConnectionService);
  protected readonly kb = inject(KeyboardService);
  private readonly nav = inject(NavController);
  private readonly live = inject(VoiceService);
  private readonly sheets = inject(ActionSheetController);
  private readonly approvals = inject(ApprovalService);

  /** The toolbar names the conversation, since the drawer no longer does it for us. Falls back
      while the list is still loading (a freshly minted chat has no meta yet). */
  /** The failed last turn, if any: from its own error, a refusal, or the chat's stored `err` (which a
      reload keeps). An agent run is read-only: it shows how it failed, with nothing to retry here. */
  protected readonly failure = computed<Failure | null>(() => {
    const id = this.id();
    const stored = this.chatList.chats().find((c) => c.id === id)?.err;
    if (this.readOnly()) return stored && !this.convo.running() ? { reason: stored, model: false, retry: null } : null;
    const refused = this.convo.refusal();
    const local = refused ? { text: refused, retry: this.convo.refusedRetry() } : undefined;
    return failedTurn(this.convo.messages(), this.convo.running(), local, stored);
  });

  protected readonly title = computed(
    () =>
      this.chatList.chats().find((c) => c.id === this.id())?.name ||
      (this.kind() === 'agent' ? 'Agent run' : 'New chat'),
  );

  protected readonly workspaceName = computed(() => this.workspaces.activeTitle() || 'the server');

  /** "HOMELAB · STANDARD / MEDIUM": where this chat runs and on what. */
  protected readonly subtitle = computed(() =>
    this.readOnly()
      ? [this.workspaces.activeTitle(), 'Agent run'].filter(Boolean).join(' · ')
      : [this.workspaces.activeTitle(), this.models.label(this.models.choiceOf(this.id()), ' / ')]
          .filter(Boolean)
          .join(' · '),
  );

  /** Waiting for a chat that has something in it. A fresh chat has nothing to wait for. */
  protected readonly loading = computed(() => {
    const id = this.id();
    return !!id && this.memory.awaiting() === id && this.convo.activeChatId() === id;
  });

  private readonly content = viewChild.required<IonContent>('content');
  private readonly composer = viewChild(ComposerComponent);
  /** Follows the newest message while the reader is at it, and offers the way back when not. */
  private readonly scrollEnd = viewChild.required(ScrollEnd);
  private lastScrollTop = 0;

  constructor() {
    // Open the chat when the route param resolves/changes (ws = the active workspace). Viewing
    // state (which drives read-marking) is tied to the Ionic page lifecycle below, NOT here —
    // an Ionic tab shell keeps a routed page ALIVE when you switch away, so Angular's onDestroy
    // never fires on tab-away; ionViewDidLeave does. Marking read only while genuinely on screen
    // is what makes a background turnEnd raise the unread dot.
    effect(() => {
      const i = this.id();
      if (!i) return;
      // A fresh chat (client-minted id) arrives here with its id already active (set by newChat) and a
      // queued first message — send it (an unknown id creates the chat on the daemon). Otherwise this
      // is an existing chat: open it for its snapshot, unless it's already the active one (don't
      // re-open — openChat resets local state and would wipe the live view).
      // The composer writes to this chat: its pictures and its model chip are this chat's.
      untracked(() => this.draft.chatId.set(this.kind() === 'user' ? i : null));
      const first = this.kind() === 'user' ? untracked(() => this.userChat.takePendingFirst()) : null;
      if (first) {
        this.convo.submit(first.text, first.extra);
      } else if (i !== untracked(() => this.convo.activeChatId())) {
        untracked(() => this.open(i));
      }
    });
  }

  /** Ask for a chat's snapshot, and say we are waiting for it — unless the list knows it is empty. */
  private open(id: string): void {
    const meta = this.chatList.chats().find((c) => c.id === id);
    if (!meta || meta.turns > 0) this.memory.expect(id);
    this.convo.openChat(id);
  }

  // Read-marking is bound to actual on-screen presence, not component lifetime: ionViewWillEnter
  // fires on first open AND on every return (tab-back / stack pop), ionViewDidLeave on every
  // leave — including a tab switch that keeps this page cached. Anything that finishes while we
  // are NOT viewing then stays unread (raises the dot in the list).
  ionViewWillEnter(): void {
    const i = this.id();
    if (i) this.chatList.startViewing(i);
    this.scrollEnd().pin(); // a freshly opened / returned chat starts at its newest message
  }

  // After the page-transition animation completes and layout is final, land on the newest message
  // with no animation. ionViewDidEnter (not an effect) is the right hook — it fires once the view
  // is actually in place, so the jump can't race an unpainted DOM. Covers a cached chat that
  // produced no new message emission on re-enter.
  ionViewDidEnter(): void {
    this.scrollEnd().pin();
  }

  ionViewDidLeave(): void {
    const i = this.id();
    if (i) this.chatList.stopViewing(i);
  }

  /** A swipe DOWN on the messages (scrollTop drops) dismisses an open keyboard, like iOS Messages.
      Following the newest message is the scroll end's (shared/conversation/scroll-end.ts). */
  protected async onScroll(): Promise<void> {
    const el = await this.content().getScrollElement();
    if (this.kb.open() && el.scrollTop < this.lastScrollTop - 4) this.kb.dismiss();
    this.lastScrollTop = el.scrollTop;
  }

  /** Edit this, from the viewer: the picture goes into the message being written, and the composer
      takes the words of what to change. */
  protected async editImage(images: readonly Image[], ref: string): Promise<void> {
    const ws = this.workspaces.active();
    const image = images.find((i) => i.ref === ref);
    if (!ws || !image) return;
    await this.draft.quote(ws, image);
    await this.composer()?.focus();
  }

  /** Send what the composer holds: the text, and the pictures uploaded for it. */
  protected send(text: string): void {
    const { images } = this.draft.take();
    this.scrollEnd().pin(); // the owner's own message: the chat goes to it and follows the answer
    this.convo.submit(text, { images });
  }

  /** Send a recorded voice note: up to be written down, then as the message, with the pictures in
      the tray. */
  protected async sendVoice(rec: Recording): Promise<void> {
    this.deliverVoice(await this.voiceNote.send(rec, this.draft.transcribe()));
  }

  protected async retryVoice(): Promise<void> {
    this.deliverVoice(await this.voiceNote.retry());
  }

  private deliverVoice(sent: SentVoiceNote | null): void {
    if (!sent) return;
    const { images } = this.draft.take();
    this.scrollEnd().pin();
    this.convo.submit(sent.transcript, { audio: sent.audio, images });
  }

  /** RETRY: the failed turn runs again on the owner's message the chat keeps, without a second bubble
      of it; a message refused before it reached the chat is sent again as it was. */
  protected retryFailed(f: Failure): void {
    if (!f.retry) return;
    if (f.retry.resend) this.convo.resend(f.retry.text, { images: f.retry.images, audio: f.retry.audio });
    else this.convo.retry();
  }

  /** The error state's Try again: ask for the snapshot once more. */
  protected reload(): void {
    const i = this.id();
    if (i) this.open(i);
  }

  /** Start over: the hero mints the id, so this only has to get us there.
   *
   * Back through NavController with the reversed camera move — leaving a chat should undo the
   * gesture that opened it rather than play some unrelated animation that lands in the same place. */
  protected newChat(): void {
    (document.activeElement as HTMLElement | null)?.blur();
    void this.nav.navigateBack(['/app/chat'], { animation: chatToHero });
  }

  /** Start a live voice conversation for the active workspace. Called straight from the tap: iOS
      lets audio start only from a user gesture. */
  protected goLive(): void {
    (document.activeElement as HTMLElement | null)?.blur();
    void this.live.start();
  }

  /**
   * A WAIT line, tapped or its Review: bring the approval sheet back at that call's question (by its
   * frame), else at this chat's, also when it was put aside with Later (features/approvals). The
   * keyboard goes, so it does not sit over the sheet.
   */
  protected review(frame?: number): void {
    (document.activeElement as HTMLElement | null)?.blur();
    this.kb.dismiss();
    const ask = frame == null ? undefined : this.approvals.pending().find((p) => p.frame === frame);
    if (ask && this.approvals.review(ask.id)) return;
    const id = this.id();
    if (!id || !this.approvals.reviewChat(id)) this.approvals.review();
  }

  /** A long press on a message: Copy, and Retry on the last answer when nothing is running. */
  protected async messageMenu(index: number): Promise<void> {
    const messages = this.convo.messages();
    const m = messages[index];
    if (!m) return;
    const regenerate = canRegenerate(messages, index, this.convo.running());
    const sheet = await this.sheets.create({
      cssClass: 'n-overlay',
      buttons: [
        { text: 'Copy', handler: () => void copy(m.content) },
        ...(regenerate ? [{ text: 'Retry', handler: () => this.convo.retry() }] : []),
        { text: 'Cancel', role: 'cancel' },
      ],
    });
    await sheet.present();
  }
}

/** Whether Retry is offered on a message: only on the LAST answer, which has an owner's message before
    it, and only when no turn is running. Retry is `chat.retry`, as on a failed turn: the daemon drops
    the answer and runs the same message again. */
export function canRegenerate(
  messages: readonly { role: 'user' | 'assistant'; content: string }[],
  index: number,
  running: boolean,
): boolean {
  if (running || index !== messages.length - 1 || messages[index]?.role !== 'assistant') return false;
  return messages.slice(0, index).some((m) => m.role === 'user');
}

async function copy(text: string): Promise<void> {
  try {
    await navigator.clipboard.writeText(text);
  } catch {
    // No clipboard (an insecure context, a refused permission): nothing to tell the owner that
    // the missing paste does not.
  }
}
