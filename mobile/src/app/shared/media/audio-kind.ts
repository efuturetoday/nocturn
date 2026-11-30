/**
 * What a recording is, read from its first bytes — the daemon's rule for a voice note's container
 * (`sniffAudio` in internal/attachment/audio.go): WebM or Ogg with Opus, MP4 or ADTS with AAC, WAV.
 * The daemon also reads an MP4's or a WebM's tracks to refuse a film; the demo, the one user of this,
 * keeps only what its own recorder made.
 */

export type AudioMime = 'audio/webm' | 'audio/ogg' | 'audio/mp4' | 'audio/aac' | 'audio/wav';

/** The most bytes one voice note may have, as the daemon's default (`NOCTURN_AUDIO_MAX_BYTES`). */
export const MAX_AUDIO_BYTES = 8 * 1024 * 1024;

const MP4_BRANDS = new Set(['M4A ', 'M4B ', 'mp41', 'mp42', 'isom', 'iso2', 'iso4', 'iso5', 'iso6', 'dash']);

/** The first 64 bytes are all it takes. */
export function sniffAudio(head: Uint8Array): AudioMime | null {
  const ascii = (from: number, to: number): string => String.fromCharCode(...head.subarray(from, to));
  const text = ascii(0, Math.min(head.length, 64));
  if (head[0] === 0x1a && head[1] === 0x45 && head[2] === 0xdf && head[3] === 0xa3 && text.includes('webm')) {
    return 'audio/webm';
  }
  if (head.length >= 36 && ascii(0, 4) === 'OggS' && ascii(28, 36) === 'OpusHead') return 'audio/ogg';
  if (head.length >= 12 && ascii(0, 4) === 'RIFF' && ascii(8, 12) === 'WAVE') return 'audio/wav';
  if (head.length >= 12 && ascii(4, 8) === 'ftyp' && MP4_BRANDS.has(ascii(8, 12))) return 'audio/mp4';
  if (head.length >= 2 && head[0] === 0xff && (head[1] & 0xf6) === 0xf0) return 'audio/aac';
  return null;
}

/** Sniff a blob by reading only its head. */
export async function sniffAudioBlob(blob: Blob): Promise<AudioMime | null> {
  return sniffAudio(new Uint8Array(await blob.slice(0, 64).arrayBuffer()));
}
