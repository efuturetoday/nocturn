import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  type OnDestroy,
} from '@angular/core';
import { NgTemplateOutlet } from '@angular/common';
import { IonModal } from '@ionic/angular/standalone';
import { NLed, NLogLine, NSheet, sheetOptions } from '../ui';
import { MarkdownComponent } from '../markdown';
import { ApprovalService } from '../../core/services/approval.service';
import { ConversationService } from '../../core/services/conversation.service';
import type { ChatMessageView } from '../../core/services/chat-view';
import { aboutOf } from '../../core/services/chat-model';
import type { Block, Source } from '../../core/protocol/nocturn-protocol';
import { TranscriptMemory } from './transcript-memory';
import { formatMs, isStop, layoutTurn, type StepLine, type StepState } from './steps';
import { StepSheetComponent } from './step-sheet';
import { VoiceNoteComponent } from './voice-note';
import { BlockComponent } from '../blocks/block';
import { NO_VERSIONS, versionsOf, type BlockVersions } from '../blocks/versions';

/** How long a press must rest on a message before it counts as a long press. */
export const LONG_PRESS_MS = 500;

const KEYS: Record<StepState, string> = { ok: 'OK', run: 'RUN', wait: 'WAIT', denied: 'DENY', failed: 'ERR' };

/**
 * One message of the transcript.
 *
 * The owner's message is the only block: a square box with a quiet fill and a hairline, inset from the left edge
 * (`--n-chat-own-indent`), its text in Sans 500. A voice note shows its recording there as a play
 * control (`app-voice-note`) with its words, the transcript, under it. The assistant's answer sits on the page at the
 * full width of the column, its tool work as log lines between the pieces of its text where the work
 * happened (`layoutTurn`), and what a call showed (a chart, a table, a diagram, a page) as a box of
 * its own there (`app-block`). Each is keyed `YOU 16:31` / `NOCTURN 16:32`.
 *
 * What a message carried for the model beside the owner's words (the item a mini-chat is about, an
 * agent run's task, a wake's note) is never shown as their text: a quiet chip above it names it
 * (`About · Shakshuka`, `Started · by you`; `aboutOf`), and a tap opens it in a sheet.
 *
 * While a turn thinks and has said nothing yet, its reasoning shows as one dim line, which folds
 * away when the answer starts; the sheet of any of its log lines still has it. A tap on a log line
 * opens that sheet; WAIT's Review emits `review` with the waiting call's id. A turn the owner
 * stopped ends in a line saying so; one that failed is told by the page, once, at the end of the
 * transcript (`app-failed-turn`).
 *
 * A long press (or a right click) emits `menu`: the page offers Copy, and Retry on the last answer.
 */
@Component({
  selector: 'app-message',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    NgTemplateOutlet,
    IonModal,
    NLed,
    NLogLine,
    NSheet,
    MarkdownComponent,
    StepSheetComponent,
    VoiceNoteComponent,
    BlockComponent,
  ],
  host: {
    '[class.own]': 'isUser()',
    '[class.answer]': '!isUser()',
    '(pointerdown)': 'pressStart($event)',
    '(pointerup)': 'pressEnd()',
    '(pointercancel)': 'pressEnd()',
    '(pointerleave)': 'pressEnd()',
    '(pointermove)': 'pressMove($event)',
    '(contextmenu)': 'contextMenu($event)',
  },
  template: `
    @if (isUser()) {
      <div class="meta">
        <span>{{ who() }}</span>
        @if (time(); as t) {
          <span>{{ t }}</span>
        }
      </div>
      @if (about(); as label) {
        <!-- What the model was given with the message: named here, read in the sheet. -->
        <div class="about-row">
          <button type="button" class="about" (click)="contextOpen.set(true)">
            <span class="label">{{ label }}</span>
          </button>
        </div>
        <ion-modal
          [isOpen]="contextOpen()"
          [breakpoints]="sheet.breakpoints"
          [initialBreakpoint]="sheet.initialBreakpoint"
          [handle]="false"
          [cssClass]="sheet.cssClass!"
          (didDismiss)="contextOpen.set(false)"
        >
          <ng-template>
            <n-sheet label="Context" [heading]="label" dismissLabel="Close" (dismiss)="contextOpen.set(false)">
              <p class="context">{{ message().context?.text }}</p>
            </n-sheet>
          </ng-template>
        </ion-modal>
      }
      <!-- Images the message sent sit here, above its text. -->
      <ng-container [ngTemplateOutlet]="media" />
      @if (message().audio; as audio) {
        <!-- A voice note: its recording, then what was heard in it. -->
        <app-voice-note [audio]="audio" [ws]="ws()" />
      }
      @if (message().content) {
        <p class="plain" [class.transcript]="!!message().audio">{{ message().content }}</p>
      }
    } @else {
      @for (s of segments(); track s.key) {
        @if (s.kind === 'text') {
          @if (s.key === firstTextKey()) {
            <ng-container [ngTemplateOutlet]="meta" />
          }
          <app-markdown class="seg text" [text]="s.text" />
        } @else if (s.kind === 'block') {
          <app-block class="seg" [block]="s.block" [versions]="versionsOfBlock(s.block)" />
        } @else {
          <n-log-line
            class="seg"
            [class]="s.line.state"
            [key]="keyOf(s.line)"
            [text]="s.line.text"
            [duration]="durationOf(s.line)"
            [wait]="s.line.state === 'wait'"
            [state]="s.line.state === 'failed' ? 'danger' : s.line.state === 'denied' ? 'off' : null"
            (click)="s.line.state === 'wait' ? review.emit(s.line.frame) : openLine(s.line.key)"
            (keydown.enter)="s.line.state === 'wait' ? review.emit(s.line.frame) : openLine(s.line.key)"
            (review)="review.emit(s.line.frame)"
          />
        }
      }
      @if (!firstTextKey() && (message().pending || !segments().length)) {
        <ng-container [ngTemplateOutlet]="meta" />
      }
      <!-- Images the assistant returns sit here, after what it says. -->
      <ng-container [ngTemplateOutlet]="media" />
      @if (message().pending && !message().content.trim()) {
        @if (thinkingLine(); as line) {
          <p class="seg thinking">{{ line }}</p>
        } @else {
          <p class="seg working" aria-label="Working"><i class="caret"></i></p>
        }
      }
      @if (stopped()) {
        <div class="seg mark" role="note">
          <span class="key"><n-led state="off" /><span>Stop</span></span>
          <span class="text">you stopped this answer before it finished</span>
        </div>
      }

      <ion-modal
        [isOpen]="!!openLineView()"
        [breakpoints]="sheet.breakpoints"
        [initialBreakpoint]="sheet.initialBreakpoint"
        [handle]="false"
        [cssClass]="sheet.cssClass!"
        (didDismiss)="openKey.set(null)"
      >
        <ng-template>
          @if (openLineView(); as line) {
            <app-step-sheet [line]="line" [thinking]="message().thinking" (closed)="openKey.set(null)" />
          }
        </ng-template>
      </ion-modal>
    }

    <!-- The slot for a message's images (slice D, media): project an element with the media
         attribute, e.g. <app-message ...><app-message-media media [images]="..." /></app-message>.
         One slot, placed by the branch above, so the same projection serves both sides. -->
    <ng-template #media><ng-content select="[media]" /></ng-template>

    <ng-template #meta>
      <div class="meta seg">
        <span>{{ who() }}</span>
        @if (time(); as t) {
          <span>{{ t }}</span>
        }
      </div>
    </ng-template>
  `,
  styleUrl: './message.scss',
})
export class MessageComponent implements OnDestroy {
  readonly message = input.required<ChatMessageView>();
  /** The message's place in the transcript, with `chatId` what its time and layout are kept by. */
  readonly index = input.required<number>();
  readonly chatId = input.required<string>();
  /** An agent run's first message is the agent's task, not something the owner typed. */
  readonly kind = input<Source>('user');
  /** The workspace a voice note's recording is fetched from. */
  readonly ws = input('');
  /** The chat's blocks grouped into versions (`blockVersions` over all its messages), so a block
      replaced later in the chat is drawn as a line to its newest version. */
  readonly versions = input<BlockVersions>(NO_VERSIONS);

  readonly review = output<number | undefined>();
  readonly menu = output<void>();

  private readonly approvals = inject(ApprovalService);
  private readonly convo = inject(ConversationService);
  private readonly memory = inject(TranscriptMemory);

  /** Half height, as the proposal's tool sheet; drag it up for the whole of a long output. */
  protected readonly sheet = sheetOptions();

  protected readonly isUser = computed(() => this.message().role === 'user');
  /** The chip a context stands as on the owner's message, '' for none. */
  protected readonly about = computed(() => (this.isUser() ? aboutOf(this.message().context) : ''));
  protected readonly contextOpen = signal(false);
  protected readonly who = computed(() => {
    if (!this.isUser()) return 'nocturn';
    return this.kind() === 'agent' ? 'Task' : 'You';
  });

  protected readonly time = computed(() => {
    const at = this.memory.stamp(this.chatId(), this.index());
    return at == null ? '' : clock(at);
  });

  protected readonly segments = computed(() => {
    const m = this.message();
    if (m.role === 'user') return [];
    const offsets = this.memory.offsets(this.chatId(), this.index(), m);
    return layoutTurn(m, offsets, this.approvals.framesIn(this.chatId()));
  });

  protected readonly firstTextKey = computed(() => this.segments().find((s) => s.kind === 'text')?.key ?? null);

  protected readonly stopped = computed(() => isStop(this.message().error ?? ''));

  /** The reasoning's newest sentence, on one line: what it is doing now, not everything it thought. */
  protected readonly thinkingLine = computed(() => {
    const text = this.message().thinking.trim();
    if (!text) return '';
    const sentences = text.split(/(?<=[.!?…])\s+/).filter((s) => s.trim());
    return sentences.at(-1) ?? text;
  });

  // The open sheet follows its line as the turn streams on, so a step that finishes while its
  // sheet is open shows its output there.
  protected readonly openKey = signal<string | null>(null);
  protected readonly openLineView = computed(() => {
    const key = this.openKey();
    if (!key) return null;
    for (const s of this.segments()) if (s.kind === 'line' && s.line.key === key) return s.line;
    return null;
  });

  // A running line's duration counts up while it runs.
  private readonly now = signal(Date.now());
  private readonly anyRunning = computed(() =>
    this.segments().some((s) => s.kind === 'line' && s.line.state === 'run' && s.line.startedAt != null),
  );

  private pressTimer: ReturnType<typeof setTimeout> | undefined;
  private pressAt: { x: number; y: number } | null = null;

  constructor() {
    effect((onCleanup) => {
      if (!this.anyRunning()) return;
      const h = setInterval(() => this.now.set(Date.now()), 200);
      onCleanup(() => clearInterval(h));
    });
  }

  ngOnDestroy(): void {
    clearTimeout(this.pressTimer);
  }

  protected versionsOfBlock(block: Block): readonly Block[] {
    return versionsOf(this.versions(), block);
  }

  protected keyOf(line: StepLine): string {
    return KEYS[line.state];
  }

  protected durationOf(line: StepLine): string {
    if (line.state === 'run') {
      const frozen = this.convo.parkedToolIds();
      if (line.startedAt == null || line.tools.some((t) => t.id != null && frozen.has(t.id))) return '';
      return formatMs(Math.max(0, this.now() - line.startedAt));
    }
    return line.durationMs != null ? formatMs(line.durationMs) : '';
  }

  protected openLine(key: string): void {
    this.openKey.set(key);
  }

  // ── long press ─────────────────────────────────────────────────────────────

  protected pressStart(e: PointerEvent): void {
    // A press on a log line or a link is that control's; only the message itself takes it.
    if ((e.target as HTMLElement | null)?.closest('n-log-line, a, button, ion-modal, app-voice-note, app-block'))
      return;
    if (e.pointerType === 'mouse' && e.button !== 0) return;
    this.pressAt = { x: e.clientX, y: e.clientY };
    clearTimeout(this.pressTimer);
    this.pressTimer = setTimeout(() => {
      this.pressAt = null;
      this.menu.emit();
    }, LONG_PRESS_MS);
  }

  protected pressMove(e: PointerEvent): void {
    // A scroll is not a press.
    if (this.pressAt && Math.hypot(e.clientX - this.pressAt.x, e.clientY - this.pressAt.y) > 8) this.pressEnd();
  }

  protected pressEnd(): void {
    this.pressAt = null;
    clearTimeout(this.pressTimer);
  }

  protected contextMenu(e: Event): void {
    if ((e.target as HTMLElement | null)?.closest('n-log-line, a, ion-modal, app-block')) return;
    e.preventDefault();
    this.pressEnd();
    this.menu.emit();
  }
}

/** A message's time as the transcript keys it: `16:31`. */
export function clock(at: number): string {
  const d = new Date(at);
  return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
}
