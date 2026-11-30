import { Injectable, inject, signal, computed, effect, untracked } from '@angular/core';
import { ConnectionService } from '../../core/services/connection.service';
import { WorkspaceService } from '../../core/services/workspace.service';
import { ApprovalService } from '../../core/services/approval.service';
import { isDemoUrl } from '../../core/demo/is-demo';
import { DENY_OPTION, type ServerEvent } from '../../core/protocol/nocturn-protocol';
import { LiveAudio, MicError } from './audio-engine';
import { DemoEngine } from './demo-engine';
import { Framer, Resampler, WIRE_RATE, uplinkFrame } from '../../shared/audio/pcm';
import {
  LevelMeter,
  PowerWindow,
  Throttle,
  VoiceDetector,
  dbfs,
  displayLevel,
  loudness,
  rms,
} from '../../shared/audio/level-meter';
import { CreditBatcher, INITIAL_CREDIT_BYTES } from './playback-queue';
import {
  INITIAL,
  reduceSession,
  type Line,
  type SessionEvent,
  type SessionState,
  type VoiceAsk,
} from './session-state';
import type { VoicePartial } from './voice.contract';

/** How often levels are read and the session is checked on. Finer than a screen frame is wasted. */
const TICK_MS = 33;
/** Speech that has stopped playing for this long is over: bridges the gap between two frames. */
const PLAYING_HOLD_MS = 180;
/** How long a handed-over turn may go unanswered before the screen stops saying "thinking". */
const THINKING_MAX_MS = 14_000;
/** How often "somebody is talking" is reported to the daemon while it is true. */
const SPEECH_PING_MS = 500;

/** What the meter and the readout read. Plain numbers, not signals: they change 30 times a second
    and the screen samples them at its own pace. */
export interface Levels {
  /** Smoothed microphone level, 0 to 1 over -60...0 dBFS (`displayLevel`). */
  mic: number;
  /** Smoothed loudspeaker level, the same scale. */
  out: number;
}

/** The demo engine's levels as an RMS for the screen: a quiet room near the scope's floor, speech
    peaks a little under full scale. */
function demoRms(level: number): number {
  return level <= 0 ? 0 : 10 ** ((-62 + 48 * level) / 20);
}

/** Whether an approval request is the spoken session's: the daemon names the voice as its holder.
    A daemon from before `holder` sends neither holder nor chat for it. */
function isVoiceAsk(e: Extract<ServerEvent, { type: 'approval.request' }>, ws: string): boolean {
  if (e.ws && e.ws !== ws) return false;
  return e.holder === 'voice' || (e.holder === undefined && !e.chatId);
}

/**
 * VoiceService runs one spoken session: the microphone out, the daemon's speech in, and what the
 * voice screen shows of it. It joins three things that know nothing of each other: the socket
 * (ConnectionService), the platform's audio (LiveAudio) and the pure rules (session-state.ts,
 * pcm.ts, level-meter.ts, playback-queue.ts).
 *
 * The protocol, as the daemon's `serve/voice.go` has it. The app sends `voice.wake` for a workspace
 * and, once the daemon answers `voice.state: listening`, streams 16 kHz mono PCM16 in binary frames
 * of 20 ms and grants the daemon the speech it may send (`voice.credit`, bytes). Speech arrives as
 * binary frames in the same format. `voice.interrupt` means drop what is queued and unplayed (the
 * model heard the user talk over it). `voice.said` and `voice.tool` carry the transcript and show
 * the model working; `voice.state: approval` says the conversation waits on a decision here, and
 * `idle` that the session is over. The app sends `voice.end` to leave, and `voice.speech` while its
 * detector hears someone, which keeps the daemon's silence window from closing on a live talker.
 *
 * The decision an approval waits on is taken on the screen, never by voice: the approval request
 * the daemon sends with it is kept here (`ask`) and answered through the ApprovalService like any
 * other. `voice.partial` (not in the daemon yet, `voice.contract.ts`) carries the words being
 * recognised.
 *
 * Echo: the platform's echo canceller is asked for and the microphone keeps streaming while a reply
 * plays, since that is what lets the model hear an interruption. `halfDuplex` is the satellite's
 * posture instead (silence upstream while the speaker runs) for a phone whose canceller proves not
 * good enough.
 */
@Injectable({ providedIn: 'root' })
export class VoiceService {
  private readonly conn = inject(ConnectionService);
  private readonly workspaces = inject(WorkspaceService);
  private readonly approvals = inject(ApprovalService);

  /** Set true to send silence upstream while a reply plays. */
  halfDuplex = false;

  private readonly _state = signal<SessionState>(INITIAL);
  readonly state = this._state.asReadonly();
  readonly phase = computed(() => this._state().phase);
  readonly lines = computed(() => this._state().lines);

  readonly heard = computed(() => this._state().heard);
  /** The approval the conversation waits on, shown as the screen's question card. */
  readonly ask = computed(() => this._state().ask);

  private readonly _active = signal(false);
  private readonly _failure = signal<string | null>(null);
  /** Why a session could not start or was lost, shown until dismissed. */
  readonly failure = this._failure.asReadonly();
  /** The screen is up: a session is running, or one failed and awaits its dismissal. */
  readonly open = computed(() => this._active() || this._failure() !== null);
  readonly active = this._active.asReadonly();

  private readonly _muted = signal(false);
  /** The microphone sends silence and nothing it hears counts as speech. */
  readonly muted = this._muted.asReadonly();

  readonly levels: Levels = { mic: 0, out: 0 };

  private ws = '';
  private audio: LiveAudio | null = null;
  private demo: DemoEngine | null = null;
  private demoStart = 0;
  private timer: ReturnType<typeof setInterval> | null = null;
  private offEvent: (() => void) | null = null;
  private offBinary: (() => void) | null = null;
  private starting = false;

  private micMeter = new LevelMeter();
  private outMeter = new LevelMeter(50, 220);
  private micWindow = new PowerWindow();
  private outWindow = new PowerWindow();
  private detector = new VoiceDetector();
  private ping = new Throttle(SPEECH_PING_MS);
  private credits = new CreditBatcher();
  private resampler: Resampler | null = null;
  private framer = new Framer();
  private streaming = false;
  private lastTick = 0;
  private lastPlayingAt = 0;
  private awaitingSince = 0;
  private wasApproval = false;

  constructor() {
    // Losing the socket ends the session: the daemon ends a spoken session when the device's last
    // connection goes, and there is nobody to hear what a dead socket would be sent.
    effect(() => {
      const connected = this.conn.connected();
      if (!connected && untracked(() => this._active())) {
        untracked(() => this.finish('The connection was lost.'));
      }
    });
  }

  /** Start a live session for the active workspace. Call it from the tap that asks for it. */
  async start(): Promise<void> {
    if (this._active() || this.starting) return;
    const ws = await this.workspaces.activeValue();
    if (!ws) {
      this._failure.set('No workspace is selected.');
      return;
    }
    if (!this.conn.connected()) {
      this._failure.set('Not connected to your daemon.');
      return;
    }
    this.starting = true;
    this._failure.set(null);
    this.ws = ws;
    const demo = isDemoUrl(this.conn.currentUrl() ?? '');
    try {
      // The microphone is asked for BEFORE the daemon is woken: a refusal must not leave a session
      // open that nobody can speak into.
      if (!demo) {
        this.audio = await LiveAudio.open();
        this.audio.onMic((block) => this.onMic(block));
        this.resampler = new Resampler(this.audio.micRate, WIRE_RATE);
        this.framer = new Framer();
      } else {
        this.demo = new DemoEngine();
      }
    } catch (err) {
      this.starting = false;
      this._failure.set(err instanceof MicError ? err.problem.message : 'The microphone could not be started.');
      return;
    }
    this.starting = false;

    this.reset();
    this._muted.set(false);
    this._state.set(INITIAL);
    this._active.set(true);
    this.offEvent = this.conn.onEvent((e) => this.onEvent(e));
    this.offBinary = this.conn.onBinary((frame) => this.onSpeech(frame));
    this.lastTick = performance.now();
    this.demoStart = this.lastTick;
    this.timer = setInterval(() => this.tick(), TICK_MS);
    this.conn.send({ cmd: 'voice.wake', ws });
  }

  /** The user's own end. */
  stop(): void {
    if (this._active()) this.conn.send({ cmd: 'voice.end', ws: this.ws });
    this.finish(null);
  }

  /** Dismiss a failure message. */
  dismiss(): void {
    this._failure.set(null);
  }

  /** Mute or unmute the microphone. Muted, it streams silence, so the daemon's own turn-taking sees
      a quiet room rather than a dropped stream. */
  toggleMute(): void {
    const muted = !this._muted();
    this._muted.set(muted);
    if (muted && this.detector.active) {
      this.detector.reset();
      this.apply({ t: 'voice', on: false });
    }
  }

  /**
   * Answer the voice's approval. Allow takes the answer that is remembered least ("once"): the voice
   * screen offers no remember choice, and a grant made in a hurry while talking should not outlive
   * the call. The approval service drops it from every list.
   */
  answer(allow: boolean): void {
    const ask = this._state().ask;
    if (!ask) return;
    this.approvals.resolve(ask.id, allow ? onceOption(ask) : DENY_OPTION);
    this.apply({ t: 'answered', id: ask.id });
  }

  /**
   * The level of one window of the scope, 0 to 1: the RMS of everything the microphone (or the
   * loudspeaker) gave since the last call. Both windows are read every bar, so neither carries old
   * sound into the trace when the scope switches from one to the other.
   */
  windowLevel(source: 'mic' | 'out'): number {
    const mic = displayLevel(this.micWindow.take());
    const out = displayLevel(this.outWindow.take());
    return source === 'mic' ? mic : out;
  }

  private reset(): void {
    this.micMeter.reset();
    this.outMeter.reset();
    this.micWindow.reset();
    this.outWindow.reset();
    this.detector.reset();
    this.credits = new CreditBatcher();
    this.streaming = false;
    this.lastPlayingAt = 0;
    this.awaitingSince = 0;
    this.wasApproval = false;
    this.levels.mic = 0;
    this.levels.out = 0;
  }

  /** Tear everything down. `because` is shown if given, otherwise the screen simply closes. */
  private finish(because: string | null): void {
    if (this._active()) this.keepTranscript(this._state().lines);
    if (this.timer !== null) clearInterval(this.timer);
    this.timer = null;
    this.offEvent?.();
    this.offBinary?.();
    this.offEvent = this.offBinary = null;
    this.audio?.close();
    this.audio = null;
    this.demo = null;
    this.streaming = false;
    this.levels.mic = this.levels.out = 0;
    const wasActive = this._active();
    this._active.set(false);
    if (wasActive && because) this._failure.set(because);
  }

  /**
   * TODO(voice-transcript): the spoken turns belong in the chat the session was opened from, so that
   * ending the call returns to a transcript that has them. The daemon does not record them yet: it
   * needs a `chatId` on `voice.wake` and to persist each `voice.said` as a message of that chat (then
   * `chat.snapshot` brings them back and this hook goes). Until then they live only as long as the
   * session, and this is the one place that would hand them over.
   */
  private keepTranscript(lines: readonly Line[]): void {
    void lines;
  }

  private apply(e: SessionEvent): void {
    const next = reduceSession(this._state(), e);
    if (next !== this._state()) this._state.set(next);
  }

  private onEvent(event: ServerEvent): void {
    const e = event as ServerEvent | VoicePartial;
    switch (e.type) {
      case 'voice.partial':
        if (e.ws === this.ws) this.apply({ t: 'heard', text: e.text, tail: e.tail });
        return;
      case 'approval.request':
        if (isVoiceAsk(e, this.ws)) {
          const ask: VoiceAsk = {
            id: e.id,
            kind: e.kind,
            target: e.target,
            tool: e.tool,
            secret: e.secret,
            args: e.args,
            options: e.options,
          };
          this.apply({ t: 'ask', ask });
        }
        return;
      case 'approval.resolved':
        this.apply({ t: 'answered', id: e.id });
        return;
      case 'voice.state':
        if (e.ws !== this.ws) return;
        if (e.state === 'idle') {
          this.finish(null);
          return;
        }
        if (e.state === 'listening' && !this._state().confirmed) this.opened();
        this.apply({ t: 'daemon', state: e.state });
        return;
      case 'voice.said':
        if (e.ws === this.ws) this.apply({ t: 'said', role: e.role, text: e.text });
        return;
      case 'voice.tool':
        if (e.ws === this.ws) this.apply({ t: 'tool', name: e.name, ok: e.ok });
        return;
      case 'voice.interrupt': {
        const freed = this.audio?.flush() ?? 0;
        const owed = this.credits.drain(freed);
        if (owed > 0) this.conn.send({ cmd: 'voice.credit', ws: this.ws, bytes: owed });
        this.apply({ t: 'interrupt' });
        return;
      }
      case 'error':
        // The daemon's refusal of the wake ("voice is not configured") arrives as a bare error.
        if (!this._state().confirmed) this.finish(e.text);
        return;
    }
  }

  /** The daemon confirmed the session: speech may flow both ways. */
  private opened(): void {
    this.streaming = true;
    if (this.audio) this.conn.send({ cmd: 'voice.credit', ws: this.ws, bytes: INITIAL_CREDIT_BYTES });
  }

  private onSpeech(frame: ArrayBuffer): void {
    this.audio?.play(frame, (bytes) => {
      const owed = this.credits.add(bytes);
      if (owed > 0) this.conn.send({ cmd: 'voice.credit', ws: this.ws, bytes: owed });
    });
  }

  private onMic(block: Float32Array): void {
    const dtMs = (block.length / (this.audio?.micRate ?? WIRE_RATE)) * 1000;
    const muted = this._muted();
    const r = muted ? 0 : rms(block);
    if (!muted) this.micWindow.addSamples(block);
    this.levels.mic = this.micMeter.update(displayLevel(dbfs(r)), dtMs);
    const level = loudness(r);

    const playing = this.audio?.playing ?? false;
    // While a reply sounds the detector would be hearing the reply: the daemon's own detector decides
    // about interruptions, and this one only says "somebody is there".
    if (!playing && !muted) {
      const change = this.detector.update(level, dtMs);
      if (change !== null) this.apply({ t: 'voice', on: change });
      if (this.detector.active && this.ping.ready(performance.now()) && this.streaming) {
        this.conn.send({ cmd: 'voice.speech' });
      }
    }

    if (!this.streaming || !this.resampler) return;
    const mute = muted || (this.halfDuplex && playing);
    for (const frame of this.framer.push(this.resampler.process(block))) {
      this.conn.sendBinary(uplinkFrame(frame, mute));
    }
  }

  private tick(): void {
    const now = performance.now();
    const dt = now - this.lastTick;
    this.lastTick = now;

    if (this.demo) {
      const t = now - this.demoStart;
      const s = this.demo.sample(t);
      const muted = this._muted();
      const mic = muted ? 0 : demoRms(s.mic);
      const out = demoRms(s.out);
      this.micWindow.addRms(mic);
      this.outWindow.addRms(out);
      this.levels.mic = this.micMeter.update(displayLevel(dbfs(mic)), dt);
      this.levels.out = this.outMeter.update(displayLevel(dbfs(out)), dt);
      this.setPlaying(s.playing, now);
      const change = this.detector.update(s.voice && !muted ? 1 : 0, dt);
      if (change !== null) this.apply({ t: 'voice', on: change });
      const approval = this._state().phase === 'approval';
      if (this.wasApproval && !approval) this.demo.decided(t);
      this.wasApproval = approval;
    } else if (this.audio) {
      const out = this.audio.outRms();
      this.outWindow.addRms(out);
      this.levels.out = this.outMeter.update(displayLevel(dbfs(out)), dt);
      this.setPlaying(this.audio.playing, now);
    }

    const s = this._state();
    if (s.phase === 'thinking') {
      this.awaitingSince ||= now;
      if (now - this.awaitingSince > THINKING_MAX_MS) this.apply({ t: 'settle' });
    } else {
      this.awaitingSince = 0;
    }
  }

  /** Playing with a short hold, so the gap between two frames is not "stopped". */
  private setPlaying(on: boolean, now: number): void {
    if (on) this.lastPlayingAt = now;
    const effective = on || now - this.lastPlayingAt < PLAYING_HOLD_MS;
    if (effective !== this._state().playing) this.apply({ t: 'playing', on: effective });
  }
}

/** The answer remembered least: "once", else the first the daemon offered (it is never empty). */
function onceOption(ask: VoiceAsk): string {
  return (ask.options.find((o) => o.recall === 'never' && !o.widen) ?? ask.options[0]).id;
}
