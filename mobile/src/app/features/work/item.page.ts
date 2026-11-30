import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { ActionSheetController, IonContent, IonFooter, IonModal } from '@ionic/angular/standalone';
import { LucideEllipsis } from '@lucide/angular';
import { ConversationService } from '../../core/services/conversation.service';
import { ChatListService } from '../../core/services/chat-list.service';
import { ConnectionService } from '../../core/services/connection.service';
import { WidgetService } from '../../core/services/widget.service';
import { WorkService } from '../../core/services/work.service';
import { WorkspaceService } from '../../core/services/workspace.service';
import type { WorkAttach, WorkItem } from '../../core/protocol/nocturn-protocol';
import {
  NAnswer,
  NButton,
  NKey,
  NLedCell,
  NLogLine,
  NNote,
  NPageHeader,
  NRow,
  NPageBody,
  NSectionHead,
  NSheet,
  NState,
  NStrip,
} from '../../shared/ui';
import { ComposerComponent } from '../../shared/composer/composer';
import { ScrollEnd } from '../../shared/conversation/scroll-end';
import type { Recording } from '../../shared/composer/recorder';
import { VoiceNoteDraft, type SentVoiceNote } from '../../shared/composer/voice-note';
import { ComposerDraft } from '../../shared/media/composer-draft';
import { PendingAttachments } from '../../shared/media/pending-attachments';
import { AttachmentService } from '../../shared/media/attachment.service';
import { prepareImage } from '../../shared/media/image-prep';
import { cancelled, pickImages, type PickSource } from '../../shared/media/picker';
import { TranscriptMemory } from '../../shared/conversation/transcript-memory';
import { clock, dayKey, dayWord } from '../../shared/time/words';
import { nowTick } from '../../shared/time/now';
import { WatchReview } from '../../shared/widgets';
import { WorkBlocks, type Tick } from './work-blocks';
import type { CallEdit } from './blocks/call-editor';
import { WorkHistory } from './history';
import { ItemChat, ItemConversation } from './item-chat';
import { withChecked } from './blocks/checklist-block';
import { byWords, statusWord, watchRows } from './work.model';
import { Navigator } from '../../core/navigation/navigator';

/**
 * One work item (ADR-32): its type's layout (`app-work-blocks`), what to do with it, its history with
 * its earlier versions (`app-work-history`, in a sheet, where one can be restored), and its
 * conversation in place — the last few messages and the composer under the page, so the owner
 * refines a draft ("shorter") or asks about a reminder without leaving. A message about a draft
 * waiting for its answer is a send-back (the daemon's `work.say`); the agent's new draft replaces
 * this one, and the page moves on to it.
 *
 * A waiting draft is answered here with one decision, as a permission is: Reject (a tap) or Hold to
 * approve, which runs the call as the fields hold it — as drafted, or as the owner changed it in the
 * editor (its targets checked again; the key then says so). A change asked of the agent is a message
 * in the conversation below, not a key; leaving the page leaves the draft waiting.
 *
 * The watches that follow the item (ADR-38) are rows under Watches, each with where it stands; one
 * whose request waits ends in REVIEW, and every row opens its request sheet, where a pending one is
 * accepted or rejected.
 */
@Component({
  selector: 'app-work-item',
  changeDetection: ChangeDetectionStrategy.OnPush,
  providers: [
    ItemConversation,
    { provide: ConversationService, useExisting: ItemConversation },
    TranscriptMemory,
    PendingAttachments,
    ComposerDraft,
    VoiceNoteDraft,
  ],
  imports: [
    IonContent,
    ScrollEnd,
    IonFooter,
    IonModal,
    NSheet,
    WorkHistory,
    NPageHeader,
    NPageBody,
    NKey,
    NButton,
    NStrip,
    NState,
    NSectionHead,
    NLogLine,
    WorkBlocks,
    ItemChat,
    ComposerComponent,
    LucideEllipsis,
    NLedCell,
    NNote,
    NAnswer,
    NRow,
    WatchReview,
  ],
  template: `
    <n-page-header [heading]="item()?.title || 'Work item'" [mono]="isDraft()" [sub]="sub()" back="/app/work">
      <ng-container end>
        <button n-key tone="bare" type="button" aria-label="More" [disabled]="!item()" (click)="more()">
          <svg lucideEllipsis [size]="20" />
        </button>
      </ng-container>
      @if (item()?.replacedBy; as next) {
        <n-strip kind="info" label="Replaced">A new draft was written instead. <button type="button" class="inline" (click)="go(next)">Open it</button></n-strip>
      }
      @if (work.error(); as e) {
        <n-strip kind="error" label="Refused">{{ e }}</n-strip>
      }
    </n-page-header>

    <ion-content #content>
      <!-- The column; inside it what the scroll-to-end key measures as it grows. -->
      <n-page-body>
        <div #body>
          @if (item(); as it) {
            <p class="meta">
              <span class="cap">{{ typeLabel() }}</span>
              @if (status(); as s) {
                <n-led-cell [state]="s.state" [word]="s.word" />
              }
              @if (when(); as w) {
                <span class="cap">{{ w }}</span>
              }
            </p>
            @if (source(); as src) {
              <button type="button" class="source" (click)="openSource()">{{ src }}</button>
            }

            <app-work-blocks
              [item]="it"
              [type]="type()"
              [ws]="ws.active() ?? ''"
              [editable]="waiting()"
              (tick)="tick($event)"
              (act)="act($event)"
              (callEdit)="edit.set($event)"
            />

            @if (waiting()) {
              <div class="answer">
                @if (edit()?.problem; as p) {
                  <n-note tone="danger" class="why">{{ p }}</n-note>
                }
                <!-- One decision, as a permission is answered: Reject (a tap) and Hold to approve as one
                     segment. Approving sends what the fields hold now, edited or not. A change is asked
                     in the conversation below. -->
                <n-answer
                  denyLabel="Reject"
                  [allowLabel]="edited() ? 'Hold to send' : 'Hold to approve'"
                  [disabled]="!!edit()?.problem"
                  (deny)="reject()"
                  (allow)="edited() ? approveEdited() : approve()"
                />
              </div>
            } @else if (it.call?.answer) {
              <div class="outcome" [class.failed]="!!it.call?.err">
                <span class="cap">{{ outcomeWord() }}</span>
                @if (it.call?.err || it.call?.result; as text) {
                  <p>{{ text }}</p>
                }
              </div>
            }

            @if (watches().length) {
              <n-section-head label="Watches" [count]="watches().length" />
              @for (w of watches(); track w.name) {
                <n-row kind="watch" interactive wrap [name]="w.title" [sub]="w.sub" (click)="reviewing.set(w.name)">
                  @if (w.pending) {
                    <button n-button kind="amber" small type="button" (click)="review(w.name, $event)">Review</button>
                  } @else {
                    <n-led-cell [state]="w.cell.state" [word]="w.cell.word" />
                  }
                </n-row>
              }
            }

            @if (it.history.length) {
              <n-section-head label="History" [link]="isDraft() ? undefined : 'Versions'" (follow)="versions.set(true)" />
              @for (h of it.history; track $index) {
                <n-log-line still [key]="stamp(h.at)">
                  {{ h.status ? h.status.toUpperCase() + (h.note ? ' · ' : '') : '' }}{{ h.note }}<span class="who"> · {{ by(h.by) }}</span>
                </n-log-line>
              }
            }

            <n-section-head label="Conversation" [link]="it.chat ? 'Open full chat' : undefined" (follow)="openChat()" />
            <app-item-chat [link]="it.chat" [draft]="waiting()" />
          } @else if (!work.loaded()) {
            <n-state kind="loading" [rows]="4" />
          } @else {
            <n-state kind="empty" title="No such item." text="It was removed, or it belongs to another workspace." />
          }
        </div>
      </n-page-body>
      @if (item()) {
        <app-scroll-end slot="fixed" start="top" [content]="content" [track]="body" [live]="convo.running()" />
      }
    </ion-content>

    <ion-modal [isOpen]="versions()" [handle]="false" [breakpoints]="[0, 1]" [initialBreakpoint]="1" cssClass="n-sheet" (didDismiss)="versions.set(false)">
      <ng-template>
        @if (item(); as it) {
          <n-sheet label="Versions" [heading]="it.title" dismissLabel="Close" (dismiss)="versions.set(false)">
            <app-work-history [item]="it" [type]="type()" [ws]="ws.active() ?? ''" (restored)="versions.set(false)" />
          </n-sheet>
        }
      </ng-template>
    </ion-modal>

    <app-watch-review [name]="reviewing()" (closed)="reviewing.set(null)" />

    @if (item()) {
      <ion-footer class="composer-bar ion-no-border">
        <app-composer
          [placeholder]="waiting() ? 'Ask for changes' : 'Ask about this'"
          [running]="convo.running()"
          [disabled]="!conn.connected()"
          [attachments]="draft.pending.items()"
          [ready]="draft.ready()"
          [note]="draft.note()"
          [attachBlocked]="!!draft.imagesRefused()"
          [voiceNotes]="draft.voiceNotes()"
          [voiceState]="voiceNote.state()"
          (send)="say($event)"
          (cancel)="convo.cancel()"
          (attach)="draft.attach()"
          (remove)="draft.pending.remove($event)"
          (retry)="draft.pending.retry($event)"
          (open)="draft.view($event)"
          (voiceNote)="sayVoice($event)"
          (voiceRetry)="retryVoice()"
          (voiceDiscard)="voiceNote.discard()"
        />
      </ion-footer>
    }
  `,
  styleUrl: './item.page.scss',
})
export class WorkItemPage {
  /** The item's id, from the route. */
  readonly id = input<string>();

  protected readonly work = inject(WorkService);
  private readonly widgets = inject(WidgetService);
  protected readonly ws = inject(WorkspaceService);
  protected readonly conn = inject(ConnectionService);
  protected readonly convo = inject(ItemConversation);
  protected readonly draft = inject(ComposerDraft);
  protected readonly voiceNote = inject(VoiceNoteDraft);
  private readonly chats = inject(ChatListService);
  private readonly attachments = inject(AttachmentService);
  private readonly sheets = inject(ActionSheetController);
  private readonly navigator = inject(Navigator);
  private readonly now = nowTick();

  protected readonly item = computed(() => this.work.item(this.id()));
  protected readonly type = computed(() => this.work.type(this.item()?.type));
  /** A parked call: answered, never edited or moved. Its type says so, not its name. */
  protected readonly isDraft = computed(() => !!this.item()?.call);
  protected readonly waiting = computed(() => this.isDraft() && this.item()?.status === 'waiting');
  protected readonly status = computed(() => {
    const it = this.item();
    return it ? statusWord(it) : null;
  });

  /** The watches that follow the item, with where each stands. */
  protected readonly watches = computed(() => watchRows(this.widgets.all(), this.id() ?? '', this.now()));
  /** The watch whose request is open in the review sheet. */
  protected readonly reviewing = signal<string | null>(null);

  protected readonly edit = signal<CallEdit | null>(null);
  protected readonly edited = computed(() => !!this.edit()?.edited);
  /** The sheet of the item's versions is open. */
  protected readonly versions = signal(false);

  /** Sent back from this page: when the agent's new draft arrives, the page moves on to it. */
  private sentBack = false;
  /** A message was just said: open the conversation again once the daemon has taken it. */
  private reopen = false;

  protected readonly sub = computed(() => {
    const it = this.item();
    if (!it) return this.ws.activeTitle();
    const c = this.work.collection(it.collection);
    // Context first, outside in: the workspace, then the collection it is in.
    return [this.ws.activeTitle(), c?.name].filter(Boolean).join(' · ');
  });

  protected readonly typeLabel = computed(() => this.type()?.label ?? this.item()?.type ?? '');

  protected readonly when = computed(() => {
    const at = this.item()?.remindAt;
    if (!at) return '';
    const d = dayWord(at, this.now());
    return `${d} ${clock(at)}`;
  });

  /** Where the item came from, in words: "From Morning mail · run", "From Dentist". */
  protected readonly source = computed(() => {
    const l = this.item()?.link;
    if (!l) return '';
    const c = this.chats.chats().find((x) => x.id === l.id);
    const name = c?.name || (l.run ? 'an agent run' : 'a chat');
    return `From ${name}`;
  });

  constructor() {
    effect(() => {
      const it = this.item();
      untracked(() => {
        if (!it) return;
        // The composer writes into the item's own chat: its model chip and its pictures are that chat's.
        this.draft.chatId.set(it.chat && !it.chat.run ? it.chat.id : null);
        this.convo.bind(it.chat, this.reopen);
        this.reopen = false;
        if (it.unread) this.work.update(it.id, { markRead: true });
        if (this.sentBack && it.replacedBy) {
          this.sentBack = false;
          this.go(it.replacedBy, true);
        }
      });
    });
    // A new item: the answer panel starts over.
    effect(() => {
      this.id();
      untracked(() => {
        this.edit.set(null);
        this.versions.set(false);
        this.reviewing.set(null);
        this.work.clearError();
      });
    });
  }

  protected review(name: string, ev: Event): void {
    ev.stopPropagation();
    this.reviewing.set(name);
  }

  protected stamp(at: string): string {
    return dayKey(at, this.now());
  }
  protected by(who: string | undefined): string {
    return byWords(who);
  }

  protected outcomeWord(): string {
    const c = this.item()?.call;
    if (!c) return '';
    if (c.err) return 'Did not run';
    switch (c.answer) {
      case 'approve':
        return 'Approved · ran';
      case 'approveEdited':
        return 'Changed and approved · ran';
      case 'sendBack':
        return 'Sent back';
      case 'reject':
        return 'Rejected';
    }
    return c.answer ?? '';
  }

  protected tick(t: Tick): void {
    const it = this.item();
    const b = this.type()?.layout[t.block];
    if (!it || !b) return;
    this.work.setData(it.id, withChecked(it.data, b.path, t.index, t.done));
  }

  protected act(block: number): void {
    const it = this.item();
    if (it) this.work.action(it.id, block);
  }

  protected approve(): void {
    const it = this.item();
    if (it) this.work.answer(it.id, 'approve');
  }

  protected approveEdited(): void {
    const it = this.item();
    const e = this.edit();
    if (it && e && !e.problem) this.work.answer(it.id, 'approveEdited', { args: e.json });
  }

  protected reject(): void {
    const it = this.item();
    if (it) this.work.answer(it.id, 'reject', {});
  }

  /** A message in the item's conversation; to a waiting draft, a send-back. */
  protected say(text: string): void {
    const it = this.item();
    if (!it) return;
    const { images } = this.draft.take();
    if (this.waiting()) this.sentBack = true;
    this.reopen = true;
    this.work.say(it.id, text, { images });
  }

  protected async sayVoice(rec: Recording): Promise<void> {
    this.deliver(await this.voiceNote.send(rec, this.draft.transcribe()));
  }
  protected async retryVoice(): Promise<void> {
    this.deliver(await this.voiceNote.retry());
  }
  private deliver(sent: SentVoiceNote | null): void {
    const it = this.item();
    if (!sent || !it) return;
    const { images } = this.draft.take();
    if (this.waiting()) this.sentBack = true;
    this.reopen = true;
    this.work.say(it.id, sent.transcript, { audio: sent.audio, images });
  }

  protected go(id: string, replace = false): void {
    void this.navigator.open(['/app/work', id], { replaceUrl: replace });
  }

  protected openChat(): void {
    const c = this.item()?.chat;
    if (!c) return;
    void this.navigator.open(c.run ? ['/app/automations', 'run', c.id] : ['/app/chat', c.id]);
  }

  protected openSource(): void {
    const l = this.item()?.link;
    if (!l) return;
    void this.navigator.open(l.run ? ['/app/automations', 'run', l.id] : ['/app/chat', l.id]);
  }

  /** The item's other actions: done or open again, move, attach, remove from its collection. */
  protected async more(): Promise<void> {
    const it = this.item();
    if (!it) return;
    const buttons: { text: string; role?: string; handler?: () => void }[] = [];
    if (it.status && !it.call) {
      if (it.status === 'done' || it.status === 'dropped') {
        buttons.push({ text: 'Open again', handler: () => this.work.update(it.id, { status: 'open' }) });
      } else {
        buttons.push({ text: 'Mark done', handler: () => this.work.update(it.id, { status: 'done' }) });
        buttons.push({ text: 'Drop', handler: () => this.work.update(it.id, { status: 'dropped' }) });
      }
    }
    if (it.popped) {
      buttons.push({ text: 'Snooze an hour', handler: () => this.snooze(it, 3_600_000) });
      buttons.push({ text: 'Snooze until tomorrow', handler: () => this.snooze(it, 86_400_000) });
    }
    if (!it.call) buttons.push({ text: 'Move to…', handler: () => void this.move(it) });
    buttons.push({ text: 'Attach…', handler: () => void this.attach(it) });
    if (it.chat) buttons.push({ text: 'Open full chat', handler: () => this.openChat() });
    buttons.push({ text: 'Cancel', role: 'cancel' });
    const sheet = await this.sheets.create({ cssClass: 'n-overlay', buttons });
    await sheet.present();
  }

  private snooze(it: WorkItem, ms: number): void {
    this.work.update(it.id, { remindAt: new Date(this.now() + ms).toISOString() });
  }

  /** Move the item to another collection, or out of every one. */
  private async move(it: WorkItem): Promise<void> {
    const buttons = [
      ...this.work
        .collections()
        .filter((c) => c.id !== it.collection)
        .map((c) => ({ text: c.name, handler: () => this.work.update(it.id, { collection: c.id }) })),
      ...(it.collection ? [{ text: 'No collection', handler: () => this.work.update(it.id, { collection: '' }) }] : []),
      { text: 'Cancel', role: 'cancel' },
    ];
    const sheet = await this.sheets.create({ cssClass: 'n-overlay', header: 'Move to', buttons });
    await sheet.present();
  }

  /** The composer's attach sheet, for the item itself: the files go onto the item, not a message. */
  private async attach(it: WorkItem): Promise<void> {
    const pick = (source: PickSource | 'pdf') => () => void this.add(it, source);
    const sheet = await this.sheets.create({
      cssClass: 'n-overlay',
      buttons: [
        { text: 'Camera', handler: pick('camera') },
        { text: 'Photos', handler: pick('photos') },
        { text: 'Files', handler: pick('files') },
        { text: 'A PDF', handler: pick('pdf') },
        { text: 'Cancel', role: 'cancel' },
      ],
    });
    await sheet.present();
  }

  private async add(it: WorkItem, source: PickSource | 'pdf'): Promise<void> {
    const ws = this.ws.active();
    if (!ws) return;
    let blobs: Blob[];
    try {
      blobs = source === 'pdf' ? await pickPdf() : await pickImages(source, 4);
    } catch (err) {
      if (!cancelled(err)) this.work.clearError();
      return;
    }
    const added: WorkAttach[] = [];
    for (const blob of blobs) {
      try {
        const body = source === 'pdf' ? blob : (await prepareImage(blob)).blob;
        const kept = await this.attachments.upload(ws, body).done;
        this.attachments.prime(ws, kept.ref, body);
        added.push({ ref: kept.ref, name: blob instanceof File ? blob.name : undefined });
      } catch {
        // A file the server would not keep is left out; the rest go on.
      }
    }
    if (!added.length) return;
    // The item as it stands now, not as it stood before the upload: an attachment another device (or
    // this one) added meanwhile is kept. After a switch the list holds the other workspace's items, so
    // the snapshot is all there is; the write still goes to the workspace the upload began in.
    const now = this.ws.active() === ws ? (this.work.item(it.id) ?? it) : it;
    const have: WorkAttach[] = now.attachments.map((a) => ({ ref: a.ref, name: a.name, durationMs: a.durationMs }));
    const fresh = added.filter((a) => !have.some((h) => h.ref === a.ref));
    this.work.setAttachments(it.id, [...have, ...fresh], ws);
  }
}

/** A PDF from the device's files. */
function pickPdf(): Promise<File[]> {
  return new Promise((resolve) => {
    const input = document.createElement('input');
    input.type = 'file';
    input.accept = 'application/pdf';
    input.onchange = () => resolve(Array.from(input.files ?? []));
    input.click();
  });
}
