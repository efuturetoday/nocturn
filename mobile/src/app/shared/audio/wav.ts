/**
 * A WAV file of PCM16 samples: the 44-byte RIFF header and the samples after it. What a voice note is
 * recorded as on every platform (16 kHz mono, `WIRE_RATE`): every transcriber takes it, every WebView
 * plays it, and two minutes are 3.8 MB. Pure, like `pcm.ts`.
 */

/** The bytes of a WAV header. */
export const WAV_HEADER_BYTES = 44;

/** A mono PCM16 WAV of `pcm` (little-endian samples, as `floatToPcm16` makes them) at `rate` Hz. */
export function wavOf(pcm: readonly ArrayBuffer[], rate: number): Blob {
  const data = pcm.reduce((n, b) => n + b.byteLength, 0);
  return new Blob([wavHeader(data, rate), ...pcm], { type: 'audio/wav' });
}

/** The header of a mono PCM16 WAV whose samples take `dataBytes` bytes. */
export function wavHeader(dataBytes: number, rate: number): ArrayBuffer {
  const h = new ArrayBuffer(WAV_HEADER_BYTES);
  const v = new DataView(h);
  const text = (at: number, s: string): void => [...s].forEach((c, i) => v.setUint8(at + i, c.charCodeAt(0)));
  text(0, 'RIFF');
  v.setUint32(4, 36 + dataBytes, true);
  text(8, 'WAVE');
  text(12, 'fmt ');
  v.setUint32(16, 16, true); // the fmt chunk's size
  v.setUint16(20, 1, true); // PCM
  v.setUint16(22, 1, true); // one channel
  v.setUint32(24, rate, true);
  v.setUint32(28, rate * 2, true); // bytes a second
  v.setUint16(32, 2, true); // bytes a sample frame
  v.setUint16(34, 16, true); // bits a sample
  text(36, 'data');
  v.setUint32(40, dataBytes, true);
  return h;
}

/** How long `dataBytes` of mono PCM16 at `rate` Hz play, in ms. */
export function pcmDurationMs(dataBytes: number, rate: number): number {
  return (dataBytes / 2 / rate) * 1000;
}
