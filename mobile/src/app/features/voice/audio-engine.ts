import { CreditLedger, GaplessScheduler } from './playback-queue';
import { WIRE_RATE, pcm16ToFloat } from '../../shared/audio/pcm';
import { rms } from '../../shared/audio/level-meter';
import { MIC_WORKLET_NAME, micWorkletUrl } from '../../shared/audio/mic-worklet';
import { describeMicError, unsupported, type MicProblem } from '../../shared/audio/mic-errors';

/** Thrown by `LiveAudio.open` with words for the person. */
export class MicError extends Error {
  constructor(readonly problem: MicProblem) {
    super(problem.message);
  }
}

/** Safari's audio session, which decides whether the silent switch mutes us and whether the
    microphone and the speaker may run together. Not in the DOM typings yet. */
interface AudioSessionLike {
  type: string;
}

/**
 * The phone's end of a live session, as Web Audio: microphone in, speech out. It is the only part of
 * the feature that touches the platform, and it knows nothing of the socket; the service gives it
 * bytes and takes bytes back.
 *
 * One AudioContext at the device's own rate carries both directions. The microphone's blocks go out
 * at that rate for the caller to resample (`onMic`), and speech comes in at the wire's 16 kHz as
 * AudioBuffers that the context resamples as it plays them. Frames are scheduled back to back on the
 * context's clock (GaplessScheduler), which is what makes a stream of 20 ms pieces sound like one
 * sentence.
 *
 * The browser's echo cancellation, noise suppression and gain control are asked for: without them
 * the model hears its own voice from the loudspeaker, and interrupting it by talking would
 * interrupt it by itself.
 */
export class LiveAudio {
  private readonly scheduler = new GaplessScheduler();
  private readonly ledger = new CreditLedger();
  private readonly out: GainNode;
  private readonly analyser: AnalyserNode;
  private readonly scratch: Float32Array<ArrayBuffer>;
  private readonly sources = new Set<AudioBufferSourceNode>();
  private onMicBlock: ((block: Float32Array) => void) | null = null;
  private closed = false;

  private constructor(
    private readonly ctx: AudioContext,
    private readonly stream: MediaStream,
    private readonly mic: MediaStreamAudioSourceNode,
    private readonly node: AudioWorkletNode,
    private readonly previousSession: string | null,
  ) {
    this.out = ctx.createGain();
    this.analyser = ctx.createAnalyser();
    this.analyser.fftSize = 1024;
    this.analyser.smoothingTimeConstant = 0;
    this.scratch = new Float32Array(this.analyser.fftSize);
    this.out.connect(this.analyser);
    this.out.connect(ctx.destination);
    node.port.onmessage = (ev: MessageEvent<Float32Array>) => this.onMicBlock?.(ev.data);
    // The worklet's output is unused; routing it nowhere would let some engines stop pulling it.
    mic.connect(node);
  }

  /**
   * Must be called from the tap that starts the session: iOS only lets an AudioContext run when it
   * was resumed by a user gesture, so the context is created and resumed before anything is awaited.
   */
  static async open(): Promise<LiveAudio> {
    const nav = navigator as Navigator & { audioSession?: AudioSessionLike };
    if (!navigator.mediaDevices?.getUserMedia || typeof AudioContext === 'undefined') {
      throw new MicError(unsupported());
    }
    let ctx: AudioContext | null = null;
    let stream: MediaStream | null = null;
    const previous = nav.audioSession?.type ?? null;
    try {
      // Play and record together; the default would mute the loudspeaker while the microphone is on.
      if (nav.audioSession) nav.audioSession.type = 'play-and-record';
      ctx = new AudioContext({ latencyHint: 'interactive' });
      void ctx.resume();
      stream = await navigator.mediaDevices.getUserMedia({
        audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: true, channelCount: 1 },
      });
      const url = micWorkletUrl();
      try {
        await ctx.audioWorklet.addModule(url);
      } finally {
        URL.revokeObjectURL(url);
      }
      await ctx.resume();
      const mic = ctx.createMediaStreamSource(stream);
      const node = new AudioWorkletNode(ctx, MIC_WORKLET_NAME, { numberOfInputs: 1, numberOfOutputs: 0 });
      return new LiveAudio(ctx, stream, mic, node, previous);
    } catch (err) {
      stream?.getTracks().forEach((t) => t.stop());
      void ctx?.close();
      if (nav.audioSession && previous !== null) nav.audioSession.type = previous;
      throw err instanceof MicError ? err : new MicError(describeMicError(err));
    }
  }

  /** The context's own sample rate, which the microphone's blocks are at. */
  get micRate(): number {
    return this.ctx.sampleRate;
  }

  onMic(fn: (block: Float32Array) => void): void {
    this.onMicBlock = fn;
  }

  /**
   * Queue a frame of speech (PCM16, 16 kHz). `played` is called with its size once it has finished,
   * which is when the daemon is owed that much credit back.
   */
  play(pcm: ArrayBuffer, played: (bytes: number) => void): void {
    if (this.closed) return;
    const samples = pcm16ToFloat(pcm);
    if (samples.length === 0) return;
    const buffer = this.ctx.createBuffer(1, samples.length, WIRE_RATE);
    buffer.copyToChannel(samples as Float32Array<ArrayBuffer>, 0);
    const src = this.ctx.createBufferSource();
    src.buffer = buffer;
    src.connect(this.out);
    const bytes = samples.length * 2;
    this.ledger.received(bytes);
    src.onended = () => {
      this.sources.delete(src);
      const freed = this.ledger.played(bytes);
      if (freed > 0) played(freed);
    };
    this.sources.add(src);
    src.start(this.scheduler.place(this.ctx.currentTime, buffer.duration));
  }

  /** Drop what is queued and not yet heard (a barge-in); returns the bytes to credit back. */
  flush(): number {
    for (const src of this.sources) {
      src.onended = null;
      try {
        src.stop();
      } catch {
        /* never started, or already over */
      }
      src.disconnect();
    }
    this.sources.clear();
    this.scheduler.clear();
    return this.ledger.flushed();
  }

  /** True while speech is queued or sounding. */
  get playing(): boolean {
    return this.scheduler.playing(this.ctx.currentTime);
  }

  /** RMS of what the loudspeaker is playing right now. */
  outRms(): number {
    this.analyser.getFloatTimeDomainData(this.scratch);
    return rms(this.scratch);
  }

  close(): void {
    if (this.closed) return;
    this.closed = true;
    this.flush();
    this.node.port.onmessage = null;
    this.mic.disconnect();
    this.stream.getTracks().forEach((t) => t.stop());
    void this.ctx.close();
    const nav = navigator as Navigator & { audioSession?: AudioSessionLike };
    if (nav.audioSession && this.previousSession !== null) nav.audioSession.type = this.previousSession;
  }
}
