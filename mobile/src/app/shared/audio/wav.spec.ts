import { describe, expect, it } from 'vitest';
import { WAV_HEADER_BYTES, pcmDurationMs, wavHeader, wavOf } from './wav';

describe('a voice note as WAV', () => {
  it('writes the header a 16 kHz mono PCM16 file has', () => {
    const v = new DataView(wavHeader(32_000, 16_000));
    const text = (at: number, n: number): string => String.fromCharCode(...new Uint8Array(v.buffer, at, n));
    expect(text(0, 4)).toBe('RIFF');
    expect(v.getUint32(4, true)).toBe(36 + 32_000);
    expect(text(8, 8)).toBe('WAVEfmt ');
    expect([v.getUint16(20, true), v.getUint16(22, true)]).toEqual([1, 1]); // PCM, mono
    expect(v.getUint32(24, true)).toBe(16_000);
    expect(v.getUint32(28, true)).toBe(32_000);
    expect([v.getUint16(32, true), v.getUint16(34, true)]).toEqual([2, 16]);
    expect(text(36, 4)).toBe('data');
    expect(v.getUint32(40, true)).toBe(32_000);
  });

  it('puts the samples after the header, in order', async () => {
    const blob = wavOf([new Uint8Array([1, 2]).buffer, new Uint8Array([3, 4]).buffer], 16_000);
    expect(blob.type).toBe('audio/wav');
    const bytes = new Uint8Array(await blob.arrayBuffer());
    expect(bytes.length).toBe(WAV_HEADER_BYTES + 4);
    expect([...bytes.subarray(WAV_HEADER_BYTES)]).toEqual([1, 2, 3, 4]);
  });

  it('knows how long it plays, and two minutes fit the daemon’s 8 MiB', () => {
    expect(pcmDurationMs(32_000, 16_000)).toBe(1000);
    expect(WAV_HEADER_BYTES + 120 * 16_000 * 2).toBeLessThan(8 * 1024 * 1024);
  });
});
