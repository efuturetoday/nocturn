/**
 * The audio format of the voice domain, and the arithmetic to reach it from whatever the phone's
 * microphone delivers. Pure: no Web Audio, so it runs under the unit tests as it runs in the
 * WebView. Shared: a live session streams it, a voice note is recorded in it (`wav.ts`).
 *
 * The daemon speaks one format on this socket in both directions: 16 kHz, mono, signed 16-bit
 * little-endian PCM, in binary WebSocket frames of 20 ms (640 bytes). A phone's microphone runs at
 * 44.1 or 48 kHz, so the uplink is resampled here; the downlink is already 16 kHz (the daemon
 * converts the model's 24 kHz itself) and only needs widening to floats.
 */

/** The wire's sample rate, in Hz, both ways. */
export const WIRE_RATE = 16_000;
/** One uplink frame: 20 ms, which is what the daemon sizes its own frames at. */
export const FRAME_SAMPLES = (WIRE_RATE * 20) / 1000;
export const FRAME_BYTES = FRAME_SAMPLES * 2;

/** Float samples in [-1, 1] to PCM16 little-endian bytes, clipped rather than wrapped. */
export function floatToPcm16(samples: Float32Array): ArrayBuffer {
  const out = new ArrayBuffer(samples.length * 2);
  const view = new DataView(out);
  for (let i = 0; i < samples.length; i++) {
    const s = Math.max(-1, Math.min(1, samples[i]));
    view.setInt16(i * 2, s < 0 ? Math.round(s * 0x8000) : Math.round(s * 0x7fff), true);
  }
  return out;
}

/** PCM16 little-endian bytes to floats in [-1, 1]. A trailing odd byte is ignored. */
export function pcm16ToFloat(bytes: ArrayBuffer): Float32Array {
  const n = Math.floor(bytes.byteLength / 2);
  const view = new DataView(bytes, 0, n * 2);
  const out = new Float32Array(n);
  for (let i = 0; i < n; i++) out[i] = view.getInt16(i * 2, true) / 0x8000;
  return out;
}

/**
 * A streaming linear resampler. Input arrives in chunks of any size and the output continues
 * seamlessly across them: the fractional read position and the last input sample are carried over,
 * so a chunk boundary leaves no click. Linear interpolation is what the daemon uses on its own
 * 24-to-16 kHz leg and is plenty for speech. When the rate goes down (48 to 16 kHz) two cascaded
 * one-pole low-passes, also carried across chunks, takes what lies above the new Nyquist frequency out first
 * so it does not fold back into the voice.
 */
export class Resampler {
  private readonly step: number;
  /** Position of the next output sample in input samples, relative to the start of the next chunk;
      -1 to 0 means between the carried sample and the chunk's first. */
  private pos = 0;
  private last = 0;
  private filtered: [number, number] = [0, 0];
  private started = false;
  private readonly alpha: number;

  constructor(
    readonly inRate: number,
    readonly outRate: number = WIRE_RATE,
  ) {
    if (inRate <= 0 || outRate <= 0) throw new Error('sample rates must be positive');
    this.step = inRate / outRate;
    // Cutoff at 0.35 of the output rate when downsampling; none when the rate rises or stays.
    this.alpha = this.step > 1 ? 1 - Math.exp((-2 * Math.PI * 0.35 * outRate) / inRate) : 1;
  }

  process(input: Float32Array): Float32Array {
    if (input.length === 0) return new Float32Array(0);
    if (this.step === 1) return input.slice();
    let src = input;
    if (this.alpha < 1) {
      src = new Float32Array(input.length);
      let [y1, y2] = this.started ? this.filtered : [input[0], input[0]];
      for (let i = 0; i < input.length; i++) {
        y1 += this.alpha * (input[i] - y1);
        y2 += this.alpha * (y1 - y2);
        src[i] = y2;
      }
      this.filtered = [y1, y2];
    }
    if (!this.started) {
      this.last = src[0];
      this.started = true;
    }
    const out: number[] = [];
    // An output sample is emitted only when the input sample after it exists, so a chunk boundary
    // never extrapolates.
    while (Math.floor(this.pos) + 1 < src.length) {
      const i0 = Math.floor(this.pos);
      const frac = this.pos - i0;
      const a = i0 < 0 ? this.last : src[i0];
      out.push(a * (1 - frac) + src[i0 + 1] * frac);
      this.pos += this.step;
    }
    this.pos -= src.length;
    this.last = src[src.length - 1];
    return Float32Array.from(out);
  }
}

/**
 * Collects samples and hands them back in whole frames, holding the remainder for the next call.
 * The daemon wants 20 ms frames; the worklet delivers whatever its quantum adds up to.
 */
export class Framer {
  private pending = new Float32Array(0);

  constructor(private readonly size: number = FRAME_SAMPLES) {}

  push(samples: Float32Array): Float32Array[] {
    const all = new Float32Array(this.pending.length + samples.length);
    all.set(this.pending);
    all.set(samples, this.pending.length);
    const frames: Float32Array[] = [];
    let at = 0;
    while (all.length - at >= this.size) {
      frames.push(all.slice(at, at + this.size));
      at += this.size;
    }
    this.pending = all.slice(at);
    return frames;
  }

  /** Samples held back, waiting for a frame to fill. */
  get held(): number {
    return this.pending.length;
  }
}

/** One uplink frame as bytes, or digital silence of the same length when `mute` (half duplex). */
export function uplinkFrame(frame: Float32Array, mute: boolean): ArrayBuffer {
  return mute ? new ArrayBuffer(frame.length * 2) : floatToPcm16(frame);
}
