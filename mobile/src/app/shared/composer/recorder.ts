import { signal } from '@angular/core';
import { LevelMeter, dbfs, displayLevel, rms } from '../audio/level-meter';
import { describeMicError, unsupported } from '../audio/mic-errors';
import { MIC_WORKLET_NAME, micWorkletUrl } from '../audio/mic-worklet';
import { Resampler, WIRE_RATE, floatToPcm16 } from '../audio/pcm';
import { pcmDurationMs, wavOf } from '../audio/wav';

/** A finished recording: its bytes, their type, and how long it runs. */
export interface Recording {
  blob: Blob;
  mime: string;
  durationMs: number;
}

/** Why the microphone could not record, in words for the person holding the phone. */
export class RecorderError extends Error {}

/** Safari's audio session (not in the DOM typings yet): play-and-record keeps the loudspeaker on. */
interface AudioSessionLike {
  type: string;
}

/**
 * Records one voice note as a 16 kHz mono PCM16 WAV, on every platform: the microphone through the
 * same AudioWorklet and resampler a live session streams with (`shared/audio`), its samples kept and
 * written behind a WAV header when it stops. WAV is what every transcriber takes and every WebView
 * plays, which neither WKWebView's MP4 nor Chrome's WebM is; two minutes are 3.8 MB.
 *
 * While it records, `level` (0 to 1, for `n-meter`) and `elapsedMs` follow it; `stop` hands back the
 * recording, `cancel` throws it away. Either releases the microphone.
 *
 * `start` must be called from the press that begins the recording: iOS lets an AudioContext run only
 * when it was resumed by a user gesture, so the context is made and resumed before anything is
 * awaited. A `stop` while it is still starting waits for it; a `cancel` ends it where it is.
 */
export class VoiceRecorder {
  private readonly _level = signal(0);
  private readonly _elapsed = signal(0);
  private readonly _active = signal(false);
  readonly level = this._level.asReadonly();
  readonly elapsedMs = this._elapsed.asReadonly();
  readonly active = this._active.asReadonly();

  private ctx: AudioContext | null = null;
  private stream: MediaStream | null = null;
  private node: AudioWorkletNode | null = null;
  private resampler: Resampler | null = null;
  /** The meter rises at once and falls slowly, as the live session's does, so speech reads as a level. */
  private readonly meter = new LevelMeter();
  private chunks: ArrayBuffer[] = [];
  private bytes = 0;
  private previousSession: string | null = null;
  private starting: Promise<void> | null = null;

  /** Whether this platform can record at all. */
  static supported(): boolean {
    return (
      typeof AudioContext !== 'undefined' &&
      typeof AudioWorkletNode !== 'undefined' &&
      !!globalThis.navigator?.mediaDevices?.getUserMedia
    );
  }

  start(): Promise<void> {
    if (this.starting || this.ctx) return this.starting ?? Promise.resolve();
    this.starting = this.open().finally(() => (this.starting = null));
    return this.starting;
  }

  private async open(): Promise<void> {
    if (!VoiceRecorder.supported()) throw new RecorderError(unsupported().message);
    const session = (navigator as Navigator & { audioSession?: AudioSessionLike }).audioSession;
    this.previousSession = session?.type ?? null;
    if (session) session.type = 'play-and-record';
    const ctx = new AudioContext();
    void ctx.resume();
    this.ctx = ctx;
    try {
      const stream = await navigator.mediaDevices.getUserMedia({
        audio: { channelCount: 1, echoCancellation: true, noiseSuppression: true, autoGainControl: true },
      });
      if (this.ctx !== ctx) {
        // Cancelled while the microphone was being opened: it is let go at once.
        stream.getTracks().forEach((t) => t.stop());
        return;
      }
      this.stream = stream;
      const url = micWorkletUrl();
      try {
        await ctx.audioWorklet.addModule(url);
      } finally {
        URL.revokeObjectURL(url);
      }
      await ctx.resume();
    } catch (err) {
      if (this.ctx === ctx) this.release();
      throw new RecorderError(describeMicError(err).message);
    }
    if (this.ctx !== ctx || !this.stream) return;
    this.resampler = new Resampler(ctx.sampleRate, WIRE_RATE);
    this.chunks = [];
    this.bytes = 0;
    this._elapsed.set(0);
    const node = new AudioWorkletNode(ctx, MIC_WORKLET_NAME, { numberOfInputs: 1, numberOfOutputs: 0 });
    node.port.onmessage = (ev: MessageEvent<Float32Array>) => this.take(ev.data);
    ctx.createMediaStreamSource(this.stream).connect(node);
    this.node = node;
    this._active.set(true);
  }

  /** One block of the microphone: resampled, kept, and read for the meter and the clock. */
  private take(block: Float32Array): void {
    if (!this.resampler) return;
    const pcm = floatToPcm16(this.resampler.process(block));
    this.chunks.push(pcm);
    this.bytes += pcm.byteLength;
    this._elapsed.set(pcmDurationMs(this.bytes, WIRE_RATE));
    const ms = (block.length / (this.ctx?.sampleRate ?? WIRE_RATE)) * 1000;
    this._level.set(this.meter.update(displayLevel(dbfs(rms(block))), ms));
  }

  /** Stop and hand back what was recorded; null when it was cancelled or never started. */
  async stop(): Promise<Recording | null> {
    if (this.starting) {
      try {
        await this.starting;
      } catch {
        return null;
      }
    }
    if (!this.resampler) return null;
    const blob = wavOf(this.chunks, WIRE_RATE);
    const durationMs = pcmDurationMs(this.bytes, WIRE_RATE);
    this.release();
    return { blob, mime: 'audio/wav', durationMs };
  }

  /** Throw the recording away; one still starting is let go once its microphone opens. */
  cancel(): void {
    this.release();
  }

  private release(): void {
    if (this.node) this.node.port.onmessage = null;
    this.node?.disconnect();
    this.stream?.getTracks().forEach((t) => t.stop());
    void this.ctx?.close().catch(() => undefined);
    const session = (navigator as Navigator & { audioSession?: AudioSessionLike }).audioSession;
    if (session && this.previousSession !== null) session.type = this.previousSession;
    this.ctx = null;
    this.stream = null;
    this.node = null;
    this.resampler = null;
    this.chunks = [];
    this.bytes = 0;
    this.previousSession = null;
    this.meter.reset();
    this._active.set(false);
    this._level.set(0);
  }
}
