import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
  viewChild,
  type OnDestroy,
} from '@angular/core';
import { IonTextarea } from '@ionic/angular/standalone';
import {
  LucideArrowUp,
  LucideChevronLeft,
  LucideChevronUp,
  LucideLock,
  LucideMic,
  LucideSquare,
  LucideTrash2,
} from '@lucide/angular';
import { KeyboardService } from '../../core/services/keyboard.service';
import { NClearKey, NKey, NLed, NMeter, NPageBody, NPlus } from '../ui';
import { ComposerTray, type TrayItem } from './tray';
import { haptic } from './haptic';
import { IDLE, clockOf, holdStep, outcome, slide, type HoldEvent, type HoldState } from './hold';
import { RecorderError, VoiceRecorder, type Recording } from './recorder';
import type { VoiceNoteState } from './voice-note';

/** A soft keyboard at least this tall is on screen: its return key breaks the line, the send key
    sends. Below it (none, or an iPad's shortcut bar over a hardware keyboard) Enter sends. */
const SOFT_KEYBOARD_PX = 120;

/** How long a hint over the field stays ("Hold the microphone to record"). */
const HINT_MS = 3500;

/** What Enter does, given the keyboard on screen: sends on a hardware keyboard, breaks the line with
    Shift, and always breaks on a phone's soft keyboard (the send key is beside it). */
export function enterAction(
  e: { key: string; shiftKey: boolean; isComposing?: boolean },
  softKeyboardPx: number,
): 'send' | 'break' | null {
  if (e.key !== 'Enter' || e.isComposing) return null;
  if (e.shiftKey || softKeyboardPx >= SOFT_KEYBOARD_PX) return 'break';
  return 'send';
}

/** The draft with words put after it: one space between, none when either is empty. */
export function appendWords(base: string, words: string): string {
  const said = words.trim();
  if (!said) return base;
  return base && !/\s$/.test(base) ? `${base} ${said}` : base + said;
}

/** What the composer's key is: the locked recording's send, stop while a turn runs, send when
    something is written, the microphone when nothing is and the server takes voice notes — else send,
    drawn off until there is something to send. */
export function goKey(s: {
  running: boolean;
  written: boolean;
  locked: boolean;
  voiceNotes: boolean;
}): 'stop' | 'send' | 'send-recording' | 'mic' {
  if (s.locked) return 'send-recording';
  if (s.running) return 'stop';
  if (s.written || !s.voiceNotes) return 'send';
  return 'mic';
}

/**
 * The composer (05): one line, one control, the same on the start page and in a chat.
 *
 * - The tray of picked pictures sits above it (`attachments`; it says what it is doing); a thumbnail
 *   opens large (`open`).
 * - Inside one outline, left to right: a quiet `+` (attach; faint ink until pressed, no box of its
 *   own), the field, and the key segment behind a hairline. The key is as tall as the field's single
 *   line and stays at the bottom when the field grows. Nothing sits in a box inside another.
 * - The key is the microphone while nothing is written and the server takes voice notes
 *   (`voiceNotes`), send when something is written, stop while a turn runs (`goKey`).
 * - Holding the microphone records a voice note (`hold.ts`): the field's segment becomes the
 *   recording's readout (a lit square, the time, the level, "slide to cancel") and a lock rises over
 *   the key. Letting go sends it (`voiceNote`), sliding left throws it away, sliding up locks it, and
 *   then a discard key and the key that stops and sends take over. A recording reaching
 *   `maxRecordMs` is sent by itself. The page sends it up (`VoiceNoteDraft`) and shows where it is
 *   (`voiceState`).
 * - The field grows with what is written, six lines, then scrolls. Enter sends on a hardware
 *   keyboard and Shift+Enter breaks the line; on a phone's soft keyboard return breaks the line.
 * - The model is not here: a chat's header sub-line chooses it, the start page's readout too.
 *
 * It owns the draft and the recording and nothing else: the page owns the pictures
 * (`PendingAttachments`), the voice note on its way and the model, and gets the text through `send`
 * once the pictures it shows are ready (`ready`). The live conversation is not here: it is the
 * header's waveform key.
 *
 * It renders no toolbar: the page's `ion-footer.composer-bar` around it is lifted by the keyboard
 * (styles.scss), and its own padding is what keeps it off the home indicator.
 */
@Component({
  selector: 'app-composer',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    IonTextarea,
    NClearKey,
    NKey,
    NMeter,
    NPageBody,
    ComposerTray,
    NPlus,
    LucideChevronLeft,
    LucideChevronUp,
    LucideLock,
    LucideMic,
    LucideArrowUp,
    LucideSquare,
    LucideTrash2,
    NLed,
  ],
  template: `
    <n-page-body end="none" class="box" (click)="focusField($event)">
      @if (note() || hint(); as line) {
        <p class="note" role="status">{{ line }}</p>
      }
      @switch (voiceState().phase) {
        @case ('sending') {
          <div class="voice-status" role="status">
            <span class="cap">Voice {{ clock(voiceDuration()) }}</span>
            <span class="text">Writing it down…</span>
          </div>
        }
        @case ('failed') {
          <div class="voice-status failed" role="alert">
            <span class="cap"><n-led state="danger" />Not sent</span>
            <span class="text">{{ voiceError() }}</span>
            <button n-key type="button" (click)="voiceRetry.emit()">Retry</button>
            <button n-key type="button" aria-label="Discard voice note" (click)="voiceDiscard.emit()">
              <svg lucideTrash2 [size]="16" [strokeWidth]="1.5" />
            </button>
          </div>
        }
      }
      @if (attachments().length) {
        <app-composer-tray
          [items]="attachments()"
          (open)="open.emit($event)"
          (remove)="remove.emit($event)"
          (retry)="retry.emit($event)"
        />
      }
      <!-- One control: attach, the field, and the key segment that sends what it holds (the
           microphone while there is nothing, stop while a turn runs). One outline, one hairline. -->
      <div class="group" [class.focused]="focused()" [class.recording]="recording()">
        <!-- The quiet end of the control: attach, faint until pressed, no box of its own. -->
        <button
          type="button"
          class="attach"
          [class.blocked]="attachBlocked()"
          aria-label="Attach pictures"
          [disabled]="disabled() || recording()"
          (click)="attach.emit()"
        >
          <n-plus />
        </button>
        <div
          class="field"
          [class.empty]="!draft()"
          [class.clearable]="!!draft()"
          [class.focused]="focused()"
          [class.covered]="recording()"
        >
          <i class="caret" aria-hidden="true"></i>
          <ion-textarea
            #field
            class="composer-field"
            [autoGrow]="true"
            [rows]="1"
            [enterkeyhint]="softKeyboard() ? 'enter' : 'send'"
            autocapitalize="sentences"
            [placeholder]="placeholder()"
            [value]="draft()"
            [disabled]="disabled()"
            [attr.aria-label]="placeholder()"
            (ionInput)="draft.set($any($event.target).value ?? '')"
            (ionFocus)="focused.set(true)"
            (ionBlur)="focused.set(false)"
            (keydown)="key($event)"
          />
          @if (draft() && !disabled()) {
            <!-- Clears the words (not the pictures) and leaves the caret in the field. -->
            <button n-clear type="button" class="clear" label="Clear the message" (click)="clearDraft()"></button>
          }
        </div>
        @if (recording()) {
          <!-- The recording, over the field's segment: what it holds, and how to stop it. -->
          <div class="rec" role="status" [attr.aria-label]="'Recording a voice note, ' + clock(recorder.elapsedMs())">
            @if (locked()) {
              <button n-key tone="bare" type="button" class="discard" aria-label="Discard voice note" (click)="discard()">
                <svg lucideTrash2 [size]="20" [strokeWidth]="1.5" />
              </button>
            }
            <i class="dot" aria-hidden="true"></i>
            <span class="clock">{{ clock(recorder.elapsedMs()) }}</span>
            <n-meter class="level" [level]="recorder.level()" [segments]="12" />
            @if (!locked()) {
              <span
                class="slide"
                [style.transform]="'translateX(' + hold().dx + 'px)'"
                [style.opacity]="1 - shares().cancel"
              >
                <svg lucideChevronLeft [size]="14" [strokeWidth]="1.5" aria-hidden="true" />Slide to cancel
              </span>
            }
          </div>
        }
        @switch (goKind()) {
          @case ('stop') {
            <button type="button" class="go" aria-label="Stop" (click)="cancel.emit()">
              <svg lucideSquare [size]="14" fill="currentColor" />
            </button>
          }
          @case ('send') {
            <button type="button" class="go" aria-label="Send" [disabled]="!canSend()" (click)="submit()">
              <svg lucideArrowUp [size]="20" [strokeWidth]="1.5" />
            </button>
          }
          @case ('send-recording') {
            <button type="button" class="go" aria-label="Send voice note" (click)="sendRecording()">
              <svg lucideArrowUp [size]="20" [strokeWidth]="1.5" />
            </button>
          }
          @case ('mic') {
            @if (held()) {
              <!-- Slide up to here to lock the recording: it rises with the finger. -->
              <div class="lock" aria-hidden="true" [style.transform]="'translateY(' + -shares().lock * 24 + 'px)'">
                <svg lucideLock [size]="16" [strokeWidth]="1.5" />
                <svg lucideChevronUp [size]="14" [strokeWidth]="1.5" />
              </div>
            }
            <button
              type="button"
              class="go mic"
              [class.held]="held()"
              aria-label="Hold to record a voice note"
              [disabled]="!canRecord()"
              (pointerdown)="micDown($event)"
              (pointermove)="micMove($event)"
              (pointerup)="step({ kind: 'up' })"
              (pointercancel)="step({ kind: 'lost' })"
              (contextmenu)="$event.preventDefault()"
            >
              <svg lucideMic [size]="20" [strokeWidth]="1.5" />
            </button>
          }
        }
      </div>
    </n-page-body>
  `,
  styleUrls: ['./composer.scss', './composer-voice.scss'],
})
export class ComposerComponent implements OnDestroy {
  readonly placeholder = input('Message nocturn');
  /** No connection: nothing can be sent, and the keys that need the server say so by being off. */
  readonly disabled = input(false);
  readonly running = input(false);
  /** The pictures picked for this message. */
  readonly attachments = input<readonly TrayItem[]>([]);
  /** Every picture is uploaded: the message may go. */
  readonly ready = input(true);
  /** One line over the tray: why a pick was cut short, or why pictures cannot go with this model. */
  readonly note = input<string | null>(null);
  /** The model takes no pictures: `+` is drawn off, and the page explains when it is tapped. */
  readonly attachBlocked = input(false);
  /** The server takes voice notes: the empty field's key is the microphone. */
  readonly voiceNotes = input(false);
  /** The voice note on its way, as the page's `VoiceNoteDraft` has it. */
  readonly voiceState = input<VoiceNoteState>({ phase: 'idle' });
  /** How long a recording may run before it is sent by itself. */
  readonly maxRecordMs = input(120_000);

  readonly send = output<string>();
  readonly cancel = output<void>();
  readonly attach = output<void>();
  readonly remove = output<string>();
  readonly retry = output<string>();
  /** A tray thumbnail was tapped: show it large. */
  readonly open = output<string>();
  /** A voice note was recorded and is to be sent. */
  readonly voiceNote = output<Recording>();
  readonly voiceRetry = output<void>();
  readonly voiceDiscard = output<void>();

  private readonly kb = inject(KeyboardService);
  private readonly field = viewChild.required<IonTextarea>('field');

  protected readonly draft = signal('');
  protected readonly focused = signal(false);
  protected readonly recorder = new VoiceRecorder();
  protected readonly hold = signal<HoldState>(IDLE);
  protected readonly hint = signal<string | null>(null);
  private hintTimer: ReturnType<typeof setTimeout> | undefined;

  protected readonly held = computed(() => this.hold().phase === 'held');
  protected readonly locked = computed(() => this.hold().phase === 'locked');
  protected readonly recording = computed(() => this.hold().phase !== 'idle');
  protected readonly shares = computed(() => slide(this.hold()));

  protected readonly softKeyboard = computed(() => this.kb.height() >= SOFT_KEYBOARD_PX);
  protected readonly hasContent = computed(() => !!this.draft().trim() || this.attachments().length > 0);
  protected readonly canSend = computed(() => !this.disabled() && this.ready() && this.hasContent());
  protected readonly goKind = computed(() =>
    goKey({
      running: this.running(),
      written: !!this.draft().trim(),
      locked: this.locked(),
      voiceNotes: this.voiceNotes() && VoiceRecorder.supported(),
    }),
  );
  /** A voice note may be recorded: connected, the pictures beside it are up, none is on its way. */
  protected readonly canRecord = computed(
    () => !this.disabled() && this.ready() && this.voiceState().phase !== 'sending',
  );
  protected readonly voiceDuration = computed(() => {
    const s = this.voiceState();
    return s.phase === 'idle' ? 0 : s.durationMs;
  });
  protected readonly voiceError = computed(() => {
    const s = this.voiceState();
    return s.phase === 'failed' ? s.error : '';
  });

  protected readonly clock = clockOf;

  constructor() {
    // A recording that reaches its length is sent, held or locked.
    effect(() => {
      if (this.recorder.elapsedMs() < this.maxRecordMs() || !untracked(this.recording)) return;
      untracked(() => void this.finish());
    });
  }

  ngOnDestroy(): void {
    this.recorder.cancel();
    clearTimeout(this.hintTimer);
  }

  /** A tap anywhere on the composer but its keys puts the caret in the field. Focused through the
      native element with preventScroll: a scripted focus otherwise scrolls the page to the field, and
      a scroll container obeys that even at overflow: hidden. */
  protected async focusField(event: Event): Promise<void> {
    if (this.recording() || (event.target as HTMLElement).closest('button, app-composer-tray')) return;
    const native = await this.field().getInputElement();
    native.focus({ preventScroll: true });
  }

  /** Put the caret in the field, as a tap would. */
  async focus(): Promise<void> {
    const native = await this.field().getInputElement();
    native.focus({ preventScroll: true });
  }

  /** Put words in the field, after what is written, and the caret after them (a suggestion). */
  async insert(text: string): Promise<void> {
    this.draft.set(appendWords(this.draft(), text) + (text.endsWith(' ') ? ' ' : ''));
    const native = await this.field().getInputElement();
    native.focus({ preventScroll: true });
    native.setSelectionRange(native.value.length, native.value.length);
  }

  protected key(e: KeyboardEvent): void {
    if (enterAction(e, this.kb.height()) !== 'send') return;
    e.preventDefault();
    this.submit();
  }

  /** The clear key: the words go, the pictures stay, and the caret stays in the field. */
  protected async clearDraft(): Promise<void> {
    this.draft.set('');
    this.field().value = '';
    const native = await this.field().getInputElement();
    native.focus({ preventScroll: true });
  }

  protected submit(): void {
    if (!this.canSend()) return;
    this.send.emit(this.draft().trim());
    this.draft.set('');
    // The element too: a draft typed and sent between two renders never reached [value], so the
    // binding would see '' to '' and leave the sent text in the field.
    this.field().value = '';
  }

  // ── the voice note ─────────────────────────────────────────────────────────

  protected micDown(e: PointerEvent): void {
    if (e.pointerType === 'mouse' && e.button !== 0) return;
    e.preventDefault();
    // Captured, so the slide is followed past the key's edge and its end is seen wherever it is.
    (e.currentTarget as HTMLElement).setPointerCapture?.(e.pointerId);
    this.step({ kind: 'down', x: e.clientX, y: e.clientY });
  }

  protected micMove(e: PointerEvent): void {
    if (this.held()) this.step({ kind: 'move', x: e.clientX, y: e.clientY });
  }

  protected step(e: HoldEvent): void {
    const { state, effect } = holdStep(this.hold(), e);
    this.hold.set(state);
    switch (effect) {
      case 'start':
        this.say(null);
        haptic('start');
        this.recorder.start().catch((err: unknown) => {
          this.hold.set(IDLE);
          this.say(err instanceof RecorderError ? err.message : 'The microphone could not be started.');
        });
        break;
      case 'lock':
        haptic('lock');
        break;
      case 'cancel':
        haptic('cancel');
        this.recorder.cancel();
        break;
      case 'send':
        void this.finish();
        break;
    }
  }

  /** The locked recording's send key. */
  protected sendRecording(): void {
    void this.finish();
  }

  /** The locked recording's discard key. */
  protected discard(): void {
    this.hold.set(IDLE);
    haptic('cancel');
    this.recorder.cancel();
  }

  /** Stop the recording and hand it to the page, unless it was too short to be one. */
  private async finish(): Promise<void> {
    this.hold.set(IDLE);
    const rec = await this.recorder.stop();
    if (!rec) return;
    if (outcome(rec.durationMs) === 'too-short') {
      this.say('Hold the microphone to record, let go to send.');
      return;
    }
    this.voiceNote.emit(rec);
  }

  private say(line: string | null): void {
    clearTimeout(this.hintTimer);
    this.hint.set(line);
    if (line) this.hintTimer = setTimeout(() => this.hint.set(null), HINT_MS);
  }
}
