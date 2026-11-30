import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import {
  IonContent,
  IonFooter,
  MenuController,
  type ViewDidLeave,
  type ViewWillEnter,
} from '@ionic/angular/standalone';
import { LucideAudioLines, LucideSearch } from '@lucide/angular';
import type { Chat } from '../../core/protocol/nocturn-protocol';
import { ApprovalService } from '../../core/services/approval.service';
import { ChatListService } from '../../core/services/chat-list.service';
import { ChatService } from '../../core/services/chat.service';
import { ConnectionService } from '../../core/services/connection.service';
import { DaemonService } from '../../core/services/daemon.service';
import { WorkspaceService } from '../../core/services/workspace.service';
import type { PendingApproval } from '../../core/services/chat-view';
import { isDemoUrl } from '../../core/demo/is-demo';
import { ComposerComponent } from '../../shared/composer/composer';
import type { Recording } from '../../shared/composer/recorder';
import { VoiceNoteDraft, VoiceNoteSettings, type SentVoiceNote } from '../../shared/composer/voice-note';
import { heroToChat } from '../../shared/hero-transition';
import { NId, NKey, NLogLine, NPageHeader, NPageBody, NRow, NSectionHead, NState, serverName } from '../../shared/ui';
import { ComposerDraft } from '../../shared/media/composer-draft';
import { PendingAttachments } from '../../shared/media/pending-attachments';
import { ModelService } from '../../shared/model/model.service';
import { VoiceService } from '../voice/voice.service';
import { McpService } from '../../core/services/mcp.service';
import { SkillService } from '../../core/services/skill.service';
import { HomeField } from './field';
import { WidgetPanel } from './widget-panel';
import { Navigator } from '../../core/navigation/navigator';

/** How many recent chats the start page offers to pick up. */
const PICK_UP = 3;
/** How many of the workspace's tools the start page offers at hand. */
const AT_HAND = 4;

/** Something the workspace has that a message can reach for: a connected MCP server or a skill. */
export interface AtHand {
  kind: 'mcp' | 'skill';
  label: string;
  /** What a tap puts in the composer. */
  text: string;
}

/** The servers and skills a message can reach for now: connected servers first (by how much they
    bring), then enabled skills. */
export function atHand(
  servers: readonly { name: string; state: string; tools: number }[],
  skills: readonly { name: string; enabled: boolean }[],
  max = AT_HAND,
): AtHand[] {
  const mcp = servers
    .filter((s) => s.state === 'connected' && s.tools > 0)
    .sort((a, b) => b.tools - a.tools)
    .map((s): AtHand => ({ kind: 'mcp', label: s.name, text: `Use ${s.name} to ` }));
  const sk = skills
    .filter((s) => s.enabled)
    .map((s): AtHand => ({ kind: 'skill', label: s.name, text: `With the ${s.name} skill, ` }));
  return [...mcp, ...sk].slice(0, max);
}

/** When a chat was last written to, as the pick-up list keys it: `16:32` today, `Tue` this week,
    `12 Oct` before. */
export function whenLabel(iso: string, now: number): string {
  const at = new Date(iso);
  const today = new Date(now);
  if (at.toDateString() === today.toDateString()) {
    return `${String(at.getHours()).padStart(2, '0')}:${String(at.getMinutes()).padStart(2, '0')}`;
  }
  const days = Math.round(
    (new Date(today.toDateString()).getTime() - new Date(at.toDateString()).getTime()) / 86_400_000,
  );
  if (days > 0 && days < 7) return at.toLocaleDateString('en-GB', { weekday: 'short' });
  return at.toLocaleDateString('en-GB', { day: 'numeric', month: 'short' });
}

/** The approvals waiting, in one line: what asks, and for what. */
export function approvalLine(pending: readonly PendingApproval[]): string {
  const first = pending[0];
  if (!first) return '';
  const what = [first.tool || first.kind, first.target].filter(Boolean).join(' → ');
  return pending.length > 1 ? `${what} and ${pending.length - 1} more` : what;
}

/** The agent runs that finished since they were last looked at, newest first. */
export function finishedRuns(chats: readonly Chat[]): Chat[] {
  return chats
    .filter((c) => c.source === 'agent' && c.turns > 0 && (!c.read || new Date(c.updated) > new Date(c.read)))
    .sort((a, b) => b.updated.localeCompare(a.updated));
}

/**
 * The start page (03), drawn as the instrument's front panel rather than a greeting:
 *
 * - the header's sub-line is a readout of the server: an LED, its name, its version and the socket's
 *   round trip, measured once a sweep; after it the model the next chat runs on, which a tap changes;
 * - behind the content a dot matrix, crossed by a sweep when the page shows or the server comes back
 *   and then still (`HomeField`);
 * - the widgets (`app-widget-panel`), each a compact cell that updates live and opens its detail;
 * - what waits for the owner as log lines keyed `WAIT` (amber, with REVIEW) and `OK`/`ERR` for runs
 *   that finished since they were looked at — absent when nothing waits;
 * - the chats to pick up as rows, the name first in Sans and when it was last written to at the right;
 * - a prompt in the title style right above the composer (the composer, with its caret, is the
 *   page's one primary), and under it the servers and skills the workspace actually has, as keys
 *   that start a message with them.
 *
 * Writing here starts a chat: its id is minted on the device, it is configured with the model the
 * chip shows, and its first message (with any pictures) is sent once its page is open.
 */
@Component({
  selector: 'app-home',
  changeDetection: ChangeDetectionStrategy.OnPush,
  providers: [PendingAttachments, ComposerDraft, VoiceNoteDraft],
  imports: [
    IonContent,
    IonFooter,
    NPageHeader,
    NPageBody,
    NKey,
    NLogLine,
    NRow,
    NSectionHead,
    NState,
    ComposerComponent,
    HomeField,
    WidgetPanel,
    LucideAudioLines,
    LucideSearch,
    NId,
  ],
  template: `
    <!-- The sub-line is the front panel's readout: an LED, where this phone is connected and the
         socket's round trip, then the model the next chat runs on, which a tap changes. -->
    <n-page-header
      heading="New chat"
      [readout]="readout()"
      [led]="connection.connected() ? 'allow' : 'off'"
      [ledHollow]="!connection.connected()"
      [sub]="connection.connected() ? draft.modelLabel() : workspaces.activeTitle()"
      [subAction]="connection.connected() ? 'Model for the new chat: ' + draft.modelLabel() : undefined"
      (subTap)="draft.chooseModel()"
    >
      <ng-container end>
        <button
          n-key
          tone="bare"
          type="button"
          aria-label="Talk live"
          [disabled]="!connection.connected()"
          (click)="talk()"
        >
          <svg lucideAudioLines [size]="20" />
        </button>
        <button n-key tone="bare" type="button" aria-label="Search chats" (click)="openDrawer()">
          <svg lucideSearch [size]="20" />
        </button>
      </ng-container>
    </n-page-header>

    <!-- Behind the content: the dot matrix, swept once when the page shows or the server comes back. -->
    <app-home-field [active]="onScreen()" [live]="connection.connected()" />

    <ion-content class="home-content">
      <n-page-body fill end="none" class="body">
        <!-- The field shows only in the empty space above: text never sits on it. -->
        <div class="panel">
        <!-- The widgets: the front panel's instruments, opaque on the page like everything read here. -->
        <app-widget-panel />

        @if (approvals.pending().length || runs().length) {
          <section aria-label="Waiting for you">
            <n-section-head label="Waiting for you" [count]="approvals.pending().length + runs().length" />
            @for (p of approvals.pending(); track p.id) {
              <n-log-line key="Wait" wait [text]="approvalText(p)" (click)="review(p.id)" (review)="review(p.id)" />
            }
            @for (run of runs(); track run.id) {
              <n-log-line
                [key]="run.err ? 'Err' : 'Ok'"
                [state]="run.err ? 'danger' : null"
                [text]="runLine(run)"
                [duration]="when(run.updated)"
                (click)="openRun(run.id)"
                (keydown.enter)="openRun(run.id)"
              />
            }
          </section>
        }

        <section aria-label="Pick up">
          <n-section-head label="Pick up" />
          @if (recent().length) {
            @for (c of recent(); track c.id) {
              <n-row class="pick" nav [name]="c.name || 'Untitled chat'" (click)="openChat(c.id)">
                <span>{{ when(c.updated) }}</span>
              </n-row>
            }
          } @else if (!listed()) {
            @if (connection.connected() || connection.state() === 'connecting') {
              <n-state kind="loading" [rows]="3" />
            } @else {
              <p class="quiet">The chats appear when {{ server() }} is reachable again.</p>
            }
          } @else {
            <n-state kind="empty" title="No chats yet" text="Write below. Every chat you start appears here to pick up." />
          }
        </section>

        <h2 class="prompt">What should nocturn do?</h2>

        @if (atHand().length) {
          <div class="hand" role="group" aria-label="At hand">
            @for (h of atHand(); track h.label) {
              <button n-key type="button" [attr.aria-label]="h.kind + ' ' + h.label" (click)="use(h.text)">
                <span class="kind">{{ h.kind }}</span><n-id>{{ h.label }}</n-id>
              </button>
            }
          </div>
        }
        </div>
      </n-page-body>
    </ion-content>

    <ion-footer class="composer-bar ion-no-border">
      <app-composer
        #composer
        placeholder="Ask nocturn"
        [disabled]="!connection.connected()"
        [attachments]="draft.pending.items()"
        [ready]="draft.ready()"
        [note]="draft.note()"
        [attachBlocked]="!!draft.imagesRefused()"
        [voiceNotes]="draft.voiceNotes()"
        [voiceState]="voiceNote.state()"
        [maxRecordMs]="voiceSettings.maxMs()"
        (send)="start($event)"
        (attach)="draft.attach()"
        (remove)="draft.pending.remove($event)"
        (retry)="draft.pending.retry($event)"
        (open)="draft.view($event)"
        (voiceNote)="startVoice($event)"
        (voiceRetry)="retryVoice()"
        (voiceDiscard)="voiceNote.discard()"
      />
    </ion-footer>
  `,
  styleUrl: './home.page.scss',
})
export class HomePage implements ViewWillEnter, ViewDidLeave {
  /** How often the readout measures the round trip. */
  private readonly MEASURE_MS = 8000;

  private readonly chat = inject(ChatService);
  private readonly chatList = inject(ChatListService);
  protected readonly models = inject(ModelService);
  protected readonly voiceNote = inject(VoiceNoteDraft);
  protected readonly voiceSettings = inject(VoiceNoteSettings);
  private readonly daemon = inject(DaemonService);
  private readonly voice = inject(VoiceService);
  private readonly navigator = inject(Navigator);
  private readonly menu = inject(MenuController);
  protected readonly approvals = inject(ApprovalService);
  protected readonly connection = inject(ConnectionService);
  protected readonly workspaces = inject(WorkspaceService);
  protected readonly draft = inject(ComposerDraft);
  private readonly mcp = inject(McpService);
  private readonly skills = inject(SkillService);
  private readonly composer = viewChild.required<ComposerComponent>('composer');

  /** The page is on screen (Ionic keeps a left page alive): the background and the readout run. */
  protected readonly onScreen = signal(false);
  /** The socket's round trip, ms, measured once a sweep. */
  private readonly rtt = signal<number | null>(null);

  /** The chat list has been answered since this page was made: an empty list is then truly empty. */
  protected readonly listed = signal(false);
  private readonly info = signal<{ name: string; version: string } | null>(null);

  protected readonly server = computed(() => this.info()?.name || serverName(this.connection.currentUrl()));
  /** `12 ms`: the socket's last round trip. */
  private readonly rttWords = computed(() => {
    const rtt = this.rtt();
    return rtt === null ? '' : `${rtt} ms`;
  });
  /** The header's readout: where this phone is connected (the workspace too, when there are several)
      and the round trip; while connecting, that it is. Nothing while offline: the strip says so. */
  protected readonly readout = computed((): string[] => {
    const where = [this.workspaces.workspaces().length > 1 ? this.workspaces.activeTitle() : '', this.server()].filter(
      Boolean,
    );
    if (this.connection.connected()) return [...where, this.info()?.version ?? '', this.rttWords()].filter(Boolean);
    if (this.connection.state() === 'connecting') return [...where, 'connecting'];
    return [];
  });
  protected readonly atHand = computed(() => atHand(this.mcp.servers(), this.skills.skills()));

  protected readonly recent = computed(() =>
    this.chatList
      .chats()
      .filter((c) => c.source !== 'agent')
      .sort((a, b) => b.updated.localeCompare(a.updated))
      .slice(0, PICK_UP),
  );
  protected readonly runs = computed(() => finishedRuns(this.chatList.chats()));

  constructor() {
    const off = this.connection.onEvent((e) => {
      if (e.type === 'chat.list' && e.kind !== 'agent') this.listed.set(true);
    });
    inject(DestroyRef).onDestroy(off);
    if (this.chatList.chats().length) this.listed.set(true);

    // Each time the socket comes up, ask the server about itself: its name and version.
    effect(() => {
      if (!this.connection.connected()) return;
      const url = untracked(() => this.connection.currentUrl());
      if (!url || isDemoUrl(url)) return;
      void this.daemon.probe(url).then((d) => d && this.info.set({ name: d.name, version: d.version }));
    });

    // Once a sweep while the page is on screen and connected: the socket's round trip, timed on the
    // cheapest question it answers (model.list).
    let sent = 0;
    const offRtt = this.connection.onEvent((e) => {
      if (e.type === 'model.list' && sent) {
        this.rtt.set(Math.round(performance.now() - sent));
        sent = 0;
      }
    });
    inject(DestroyRef).onDestroy(offRtt);
    effect((onCleanup) => {
      if (!this.onScreen() || !this.connection.connected()) {
        this.rtt.set(null);
        return;
      }
      const ping = (): void => {
        sent = performance.now();
        this.connection.send({ cmd: 'model.list' });
      };
      ping();
      const h = setInterval(ping, this.MEASURE_MS);
      onCleanup(() => clearInterval(h));
    });
  }

  ionViewWillEnter(): void {
    this.onScreen.set(true);
  }

  ionViewDidLeave(): void {
    this.onScreen.set(false);
  }

  /** A waiting approval as a log line: what asks, and for what. */
  protected approvalText(p: PendingApproval): string {
    return approvalLine([p]);
  }

  /** Put an at-hand tool's opening words in the composer. */
  protected use(text: string): void {
    this.composer().insert(text);
  }

  /** A finished run's sub-line: what it said (or how it failed) and when. */
  protected runLine(run: Chat): string {
    return [run.err || run.preview, this.when(run.updated)].filter(Boolean).join(' · ');
  }

  protected when(iso: string): string {
    return whenLabel(iso, Date.now());
  }

  /** Start a chat: mint its id, give it the chip's model, queue its first message and go there.
   *
   * Opened on top of the start page with the camera move of its own (shared/hero-transition.ts). */
  protected start(text: string, audio?: SentVoiceNote): void {
    const { images, choice } = this.draft.take();
    if (!text.trim() && !images.length && !audio) return;
    const id = this.chat.newChat();
    this.models.configure(id, choice);
    this.chat.queueFirstMessage(audio ? audio.transcript : text, { images, ...(audio ? { audio: audio.audio } : {}) });
    void this.navigator.open(['/app/chat', id], { animation: heroToChat });
  }

  /** A voice note recorded here starts a chat as a typed message does, once it is written down. */
  protected async startVoice(rec: Recording): Promise<void> {
    const sent = await this.voiceNote.send(rec, this.draft.transcribe());
    if (sent) this.start('', sent);
  }

  protected async retryVoice(): Promise<void> {
    const sent = await this.voiceNote.retry();
    if (sent) this.start('', sent);
  }

  /** The header's waveform key: a live conversation. Called straight from the tap: iOS lets audio
      start only from a user gesture. */
  protected talk(): void {
    (document.activeElement as HTMLElement | null)?.blur();
    void this.voice.start();
  }

  protected openDrawer(): void {
    void this.menu.open('main');
  }

  /** A waiting question opens its own sheet, here, at that question: no detour through the Inbox. */
  protected review(id: string): void {
    if (!this.approvals.review(id)) void this.navigator.open(['/app/inbox']);
  }

  protected openRun(id: string): void {
    void this.navigator.open(['/app/automations/run', id]);
  }

  protected openChat(id: string): void {
    void this.navigator.open(['/app/chat', id]);
  }
}
