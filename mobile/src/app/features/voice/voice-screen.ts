import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { LucideChevronLeft, LucideKeyboard, LucideMicOff, LucideX } from '@lucide/angular';
import { NAnswer, NKey, NMeter, NPageBody, NState, NStrip } from '../../shared/ui';
import { ApprovalService } from '../../core/services/approval.service';
import { ConnectionService } from '../../core/services/connection.service';
import { WorkspaceService } from '../../core/services/workspace.service';
import { VoiceService } from './voice.service';
import { NScope } from './scope';
import { kindQuestion } from '../../core/kinds';
import { prefersReducedMotion } from './reduced-motion';
import type { ScopeMode } from './scope-model';
import type { Phase } from './session-state';

const WORDS: Record<Phase, string> = {
  connecting: 'Connecting',
  listening: 'Listening',
  thinking: 'Thinking',
  speaking: 'Speaking',
  approval: 'Waiting for your approval',
  ended: '',
};

/** The meter's segments (a-spec, section 3). */
const SEGMENTS = 28;
/** The meter and the readout are sampled from the service's levels at this pace; under reduced
    motion the meter changes at most ten times a second. */
const SAMPLE_MS = 50;
const SAMPLE_REDUCED_MS = 100;
/** The decibel readout changes slower than the meter, so it can be read. */
const READOUT_MS = 250;
/** How many lines the transcript shows: the conversation's last words. */
const LINES = 3;

/**
 * Voice mode (mock screens 10 and 11): a full-screen layer over the chat it was opened from, which
 * is what ending it returns to. Mounted once in the app root like the other global layers and shown
 * by a pure binding on the service's `open()`.
 *
 * Top to bottom: the header, the readout (the state's word, the level in decibels), the scope trace
 * with its time axis, the level meter, the approval's question when the conversation waits on one,
 * the transcript, and three keys. The trace is the state: the microphone while listening, the
 * loudspeaker while speaking, a flat line with a travelling tick while thinking, held still and amber
 * while it waits. Under reduced motion the trace holds still and only the meter moves.
 *
 * A spoken "yes" never approves: the question is answered here, with Deny or by holding Allow. The
 * layer sits below the app's approval layer, so an approval that is not the voice's is answered on
 * top of it; while its own question is the only one open it rises above it, so that question is
 * answered once, here.
 */
@Component({
  selector: 'app-voice-screen',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    NScope,
    NMeter,
    NAnswer,
    NKey,
    NPageBody,
    NState,
    NStrip,
    LucideChevronLeft,
    LucideMicOff,
    LucideKeyboard,
    LucideX,
  ],
  templateUrl: './voice-screen.html',
  styleUrl: './voice-screen.scss',
})
export class VoiceScreenComponent {
  protected readonly voice = inject(VoiceService);
  protected readonly conn = inject(ConnectionService);
  private readonly approvals = inject(ApprovalService);
  private readonly workspaces = inject(WorkspaceService);
  private readonly reduced = prefersReducedMotion();

  protected readonly segments = SEGMENTS;
  protected readonly phase = this.voice.phase;
  protected readonly waiting = computed(() => this.phase() === 'approval');
  /** The voice's own question, shown while the conversation waits on it. */
  protected readonly question = computed(() => (this.waiting() ? this.voice.ask() : null));
  protected readonly questionText = computed(() => {
    const a = this.question();
    return a ? kindQuestion(a.kind, a.target) : '';
  });

  protected readonly workspace = computed(() => this.workspaces.activeTitle());
  protected readonly sub = computed(() => {
    const ws = this.workspace();
    if (this.waiting()) return ws;
    return ws ? `${ws} · asks on this phone, never by voice` : 'Asks on this phone, never by voice';
  });

  protected readonly word = computed(() => {
    if (this.voice.muted() && this.phase() === 'listening') return 'Muted';
    return WORDS[this.phase()];
  });

  /** The readout's square: blinking while it listens, hollow while it cannot hear, lit otherwise
      (amber while it waits, by the readout's colour). */
  protected readonly square = computed(() => {
    const p = this.phase();
    if (p === 'connecting' || (this.voice.muted() && p === 'listening')) return 'hollow';
    if (p === 'listening' && !this.reduced()) return 'blink';
    return 'lit';
  });

  private readonly source = computed<'mic' | 'out'>(() => (this.phase() === 'speaking' ? 'out' : 'mic'));
  protected readonly level = signal(0);
  private readonly db = signal(-60);

  protected readonly readout = computed(() => {
    if (this.waiting()) return 'held';
    if (this.source() === 'mic' && this.voice.muted()) return 'mic · off';
    return `${this.source()} · ${formatDb(this.db())}`;
  });

  protected readonly scopeMode = computed<ScopeMode>(() => {
    const p = this.phase();
    if (p === 'approval' || p === 'ended') return 'held';
    if (this.reduced()) return 'still';
    return p === 'thinking' ? 'flat' : 'live';
  });

  /** The scope's sample: one window of whichever side is sounding. */
  protected readonly sample = (): number => this.voice.windowLevel(untracked(this.source));

  /** The last lines, newest first (the column is reversed so the newest sits on the keys). While the
      conversation waits only the assistant's last word is kept, so the question has the room. */
  protected readonly recent = computed(() => {
    const lines = this.voice.lines();
    const keep = this.waiting() ? 1 : this.voice.heard() ? LINES - 1 : LINES;
    return lines.slice(-keep).reverse();
  });

  /** Above the app's approval layer only while the voice's own question is the only one open. */
  protected readonly above = computed(() => {
    const own = this.question();
    return own !== null && this.approvals.pending().every((p) => p.id === own.id);
  });

  constructor() {
    let timer: ReturnType<typeof setInterval> | null = null;
    const stop = (): void => {
      if (timer !== null) clearInterval(timer);
      timer = null;
    };
    effect(() => {
      const running = this.voice.active();
      const every = this.reduced() ? SAMPLE_REDUCED_MS : SAMPLE_MS;
      stop();
      if (!running) {
        this.level.set(0);
        return;
      }
      let readoutAt = 0;
      timer = setInterval(() => {
        const lv = this.voice.levels;
        const v = untracked(this.source) === 'out' ? lv.out : lv.mic;
        // Whole segments only: the meter draws nothing finer, and an unchanged value redraws nothing.
        this.level.set(Math.round(v * SEGMENTS) / SEGMENTS);
        const now = performance.now();
        if (now >= readoutAt) {
          this.db.set(Math.round(-60 + 60 * v));
          readoutAt = now + READOUT_MS;
        }
      }, every);
    });
    inject(DestroyRef).onDestroy(stop);
  }

  /** Back and END: the call is over and the chat underneath is what remains. */
  protected end(): void {
    if (this.voice.active()) this.voice.stop();
    else this.voice.dismiss();
  }

  /** TYPE: the call ends and the chat's own field takes the words. */
  protected type(): void {
    this.end();
    setTimeout(() => document.querySelector<HTMLElement>('app-composer input, app-composer textarea')?.focus());
  }

  protected retry(): void {
    this.voice.dismiss();
    void this.voice.start();
  }
}

/** `−18 dB`, with a true minus sign. */
function formatDb(db: number): string {
  return db < 0 ? `−${-db} dB` : `${db} dB`;
}
