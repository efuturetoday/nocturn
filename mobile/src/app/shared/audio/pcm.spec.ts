import { describe, it, expect } from 'vitest';
import { FRAME_BYTES, FRAME_SAMPLES, Framer, Resampler, floatToPcm16, pcm16ToFloat, uplinkFrame } from './pcm';

function tone(freq: number, rate: number, seconds: number, amp = 0.5): Float32Array {
  const out = new Float32Array(Math.round(rate * seconds));
  for (let i = 0; i < out.length; i++) out[i] = amp * Math.sin((2 * Math.PI * freq * i) / rate);
  return out;
}

describe('the wire format', () => {
  it('a frame is 20 ms of 16 kHz mono PCM16: 320 samples, 640 bytes', () => {
    expect(FRAME_SAMPLES).toBe(320);
    expect(FRAME_BYTES).toBe(640);
  });

  it('writes little-endian signed 16-bit and clips instead of wrapping', () => {
    const bytes = new Uint8Array(floatToPcm16(Float32Array.from([0, 1, -1, 2, -2, 0.5])));
    const view = new DataView(bytes.buffer);
    expect(view.getInt16(0, true)).toBe(0);
    expect(view.getInt16(2, true)).toBe(32767);
    expect(view.getInt16(4, true)).toBe(-32768);
    expect(view.getInt16(6, true)).toBe(32767); // 2 clips to full scale, it does not wrap negative
    expect(view.getInt16(8, true)).toBe(-32768);
    expect(view.getInt16(10, true)).toBe(16384);
    // little-endian: 0x7FFF is FF 7F
    expect([bytes[2], bytes[3]]).toEqual([0xff, 0x7f]);
  });

  it('round-trips within one quantisation step', () => {
    const src = tone(440, 16000, 0.05);
    const back = pcm16ToFloat(floatToPcm16(src));
    expect(back.length).toBe(src.length);
    for (let i = 0; i < src.length; i++) expect(Math.abs(back[i] - src[i])).toBeLessThan(1 / 16000);
  });

  it('ignores a trailing odd byte of a speech frame', () => {
    expect(pcm16ToFloat(new ArrayBuffer(641)).length).toBe(320);
  });

  it('sends silence of the same length when muted (half duplex)', () => {
    const frame = tone(300, 16000, 0.02);
    const muted = new Uint8Array(uplinkFrame(frame, true));
    expect(muted.length).toBe(FRAME_BYTES);
    expect(muted.every((b) => b === 0)).toBe(true);
    expect(new Uint8Array(uplinkFrame(frame, false)).some((b) => b !== 0)).toBe(true);
  });
});

describe('Resampler', () => {
  it('passes samples through at the same rate', () => {
    const r = new Resampler(16000, 16000);
    const x = tone(200, 16000, 0.02);
    expect(Array.from(r.process(x))).toEqual(Array.from(x));
  });

  it('turns 48 kHz into 16 kHz: three samples become one', () => {
    const r = new Resampler(48000, 16000);
    const out = r.process(new Float32Array(4800));
    expect(Math.abs(out.length - 1600)).toBeLessThanOrEqual(1);
  });

  it('turns 44.1 kHz into 16 kHz at the right ratio', () => {
    const r = new Resampler(44100, 16000);
    let total = 0;
    for (let i = 0; i < 100; i++) total += r.process(new Float32Array(441)).length;
    expect(Math.abs(total - 16000)).toBeLessThanOrEqual(2);
  });

  it('keeps a speech-band tone at its level', () => {
    const r = new Resampler(48000, 16000);
    const out = r.process(tone(1000, 48000, 0.5, 0.5));
    let sum = 0;
    let n = 0;
    for (let i = 100; i < out.length; i++, n++) sum += out[i] * out[i];
    expect(Math.sqrt(sum / n)).toBeCloseTo(0.5 / Math.SQRT2, 1);
    // and at its frequency: one rising zero crossing per millisecond
    let crossings = 0;
    for (let i = 101; i < out.length; i++) if (out[i - 1] < 0 && out[i] >= 0) crossings++;
    expect(Math.abs(crossings - (out.length - 101) / 16)).toBeLessThanOrEqual(2);
  });

  it('does not fold a tone above the new Nyquist back into the voice', () => {
    const r = new Resampler(48000, 16000);
    const out = r.process(tone(11000, 48000, 0.2, 0.5)); // above 8 kHz: must be filtered away
    let peak = 0;
    for (let i = 20; i < out.length; i++) peak = Math.max(peak, Math.abs(out[i]));
    expect(peak).toBeLessThan(0.15);
  });

  it('is seamless across chunk boundaries however the input is cut', () => {
    const x = tone(700, 48000, 0.3, 0.6);
    const whole = new Resampler(48000, 16000).process(x);
    const pieces: number[] = [];
    const r = new Resampler(48000, 16000);
    for (let at = 0; at < x.length;) {
      const n = 1 + ((at * 7) % 97); // irregular chunk sizes
      pieces.push(...r.process(x.subarray(at, at + n)));
      at += n;
    }
    expect(Math.abs(pieces.length - whole.length)).toBeLessThanOrEqual(1);
    for (let i = 0; i < Math.min(pieces.length, whole.length); i++) expect(pieces[i]).toBeCloseTo(whole[i], 5);
  });

  it('upsamples too (a 8 kHz context)', () => {
    const r = new Resampler(8000, 16000);
    const out = r.process(new Float32Array(800));
    expect(Math.abs(out.length - 1600)).toBeLessThanOrEqual(2);
  });

  it('rejects a rate that is not positive', () => {
    expect(() => new Resampler(0)).toThrow();
  });
});

describe('Framer', () => {
  it('cuts whole frames and holds the remainder', () => {
    const f = new Framer();
    expect(f.push(new Float32Array(100))).toHaveLength(0);
    expect(f.held).toBe(100);
    const frames = f.push(new Float32Array(600));
    expect(frames).toHaveLength(2);
    expect(frames.every((x) => x.length === FRAME_SAMPLES)).toBe(true);
    expect(f.held).toBe(60);
  });

  it('keeps the samples in order across pushes', () => {
    const f = new Framer(4);
    const out = [...f.push(Float32Array.from([1, 2, 3])), ...f.push(Float32Array.from([4, 5, 6, 7, 8, 9]))];
    expect(out.map((x) => Array.from(x))).toEqual([
      [1, 2, 3, 4],
      [5, 6, 7, 8],
    ]);
    expect(f.held).toBe(1);
  });
});
