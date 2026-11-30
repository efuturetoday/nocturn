/**
 * What an image is, read from its first bytes — the same rule as the daemon's `attachment.Sniff`
 * (internal/attachment/attachment.go), so the app knows before uploading what the daemon will say:
 * JPEG, PNG and WebP are kept, HEIC/HEIF is refused by name (the app converts it first), anything
 * else is not an image the daemon takes.
 */

/** The types the daemon keeps. */
export type KeptMime = 'image/jpeg' | 'image/png' | 'image/webp';

export type ImageKind = KeptMime | 'heic' | null;

/** The most bytes one image may have, as the daemon's default (`NOCTURN_ATTACHMENT_MAX_BYTES`). */
export const MAX_IMAGE_BYTES = 10 * 1024 * 1024;

/** The most images one message may carry, as the daemon's default (`NOCTURN_ATTACHMENT_PER_MESSAGE`).
    A daemon set otherwise says so when a submit carries more (`perMessageLimit`). */
export const MAX_IMAGES_PER_MESSAGE = 4;

const HEIF_BRANDS = new Set(['heic', 'heix', 'heim', 'heis', 'hevc', 'hevx', 'hevm', 'hevs', 'mif1', 'msf1']);

/** The first 12 bytes are all it takes. */
export function sniffImage(head: Uint8Array): ImageKind {
  const ascii = (from: number, to: number): string => String.fromCharCode(...head.subarray(from, to));
  if (head.length >= 3 && head[0] === 0xff && head[1] === 0xd8 && head[2] === 0xff) return 'image/jpeg';
  if (head.length >= 8 && ascii(0, 8) === '\x89PNG\r\n\x1a\n') return 'image/png';
  if (head.length >= 12 && ascii(0, 4) === 'RIFF' && ascii(8, 12) === 'WEBP') return 'image/webp';
  if (head.length >= 12 && ascii(4, 8) === 'ftyp' && HEIF_BRANDS.has(ascii(8, 12))) return 'heic';
  return null;
}

/** Sniff a blob by reading only its head. */
export async function sniffBlob(blob: Blob): Promise<ImageKind> {
  return sniffImage(new Uint8Array(await blob.slice(0, 12).arrayBuffer()));
}

/** The limit a daemon states in its refusal of a submit ("a message carries at most 6 images, got
    7"), or null when the text is not that refusal. */
export function perMessageLimit(text: string): number | null {
  const m = /carries at most (\d+) images/.exec(text);
  return m ? Number(m[1]) : null;
}
