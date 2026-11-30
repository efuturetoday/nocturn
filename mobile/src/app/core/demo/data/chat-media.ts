/**
 * Pictures, voice notes and models in chats: the demo's model presets, `model.list`,
 * `chat.configure`, and the images and recordings a demo chat keeps.
 *
 * Images and recordings travel over HTTP on a real daemon (`POST /attachments/{ws}`, ADR-30 and
 * ADR-31), not over the socket this daemon answers. The demo has no host to POST to, so
 * `AttachmentService` hands the bytes to `demoUpload` instead and reads them back with `demoFile`: the
 * store below is the demo's `attachments/` folder. It applies the daemon's rules — the type read from
 * the bytes, HEIC refused, the size limits — so the app's error paths are the real ones. A recording
 * is "transcribed" into one canned sentence (`DEMO_TRANSCRIPT`), as the daemon answers an upload with
 * what Gemini heard. It lives for the app's lifetime, as the demo's chats do.
 */

import type {
  Attachment,
  Audio,
  ClientCommand,
  Effort,
  Image,
  ImageModel,
  ModelPreset,
} from '../../protocol/nocturn-protocol';
import { MAX_IMAGE_BYTES, sniffBlob } from '../../../shared/media/image-kind';
import { MAX_AUDIO_BYTES, sniffAudioBlob } from '../../../shared/media/audio-kind';
import type { DemoContext, DemoDomain } from '../demo-domain';

/** The demo's presets, as an owner would name them in models.json. Quick takes no pictures and no
    effort, so the app's "this model takes none" paths can be seen; Omni hears a voice note as it is. */
export const DEMO_PRESETS: ModelPreset[] = [
  { name: 'quick', label: 'Quick', model: 'gpt-5-mini', images: false, audio: false, effort: false },
  { name: 'standard', label: 'Standard', model: 'gpt-5', images: true, audio: false, effort: true },
  { name: 'deep', label: 'Deep', model: 'gpt-5-pro', images: true, audio: false, effort: true },
  { name: 'omni', label: 'Omni', model: 'omni-audio', images: true, audio: true, effort: true },
];
export const DEMO_DEFAULT_PRESET = 'standard';

/** The demo's image model, as an owner names one in models.json (`imageModel`): it edits, at the
    price OpenRouter lists. */
export const DEMO_IMAGE_MODEL: ImageModel = {
  label: 'Nano Banana',
  model: 'google/gemini-2.5-flash-image',
  edits: true,
  price: 0.039,
};

/** Who the demo says hears its voice notes, as a daemon with a Gemini key says it. */
export const DEMO_VOICE_NOTES = { by: 'Google Gemini (gemini-3.5-flash)' };

/** What the demo hears in every recording: the words a real daemon would have Gemini write down. */
export const DEMO_TRANSCRIPT =
  'Check whether any open issue mentions the release, and post a summary to the team channel.';

/** How an upload the demo refuses is answered: the status and text the daemon would send. */
export class DemoUploadError extends Error {
  constructor(
    readonly status: number,
    text: string,
  ) {
    super(text);
  }
}

const kept = new Map<string, { blob: Blob; mime: string }>();
/** The recordings the demo wrote down at their upload. */
const transcribed = new Set<string>();

/** What the demo wrote down from a kept recording, '' when nothing was. */
export function demoTranscript(ref: string): string {
  return transcribed.has(ref) ? DEMO_TRANSCRIPT : '';
}

/** Keep an image or a recording as the daemon would: by the SHA-256 of its bytes, its type from those
    bytes, a recording answered with its transcript when one is asked for (`transcribe`). Progress is
    reported in steps over a short while, so the tray's bar has something to show. */
export async function demoUpload(
  blob: Blob,
  progress?: (share: number) => void,
  transcribe = false,
): Promise<Attachment> {
  const audio = await sniffAudioBlob(blob);
  if (audio) {
    if (blob.size > MAX_AUDIO_BYTES) throw new DemoUploadError(413, 'attachment: larger than the limit');
    const ref = await digest(blob);
    kept.set(ref, { blob, mime: audio });
    if (!transcribe) return { ref, mime: audio, size: blob.size };
    await new Promise((r) => setTimeout(r, 700)); // the time a transcriber takes
    transcribed.add(ref);
    return { ref, mime: audio, size: blob.size, transcript: DEMO_TRANSCRIPT };
  }
  // A PDF, which a work item may hold (the daemon keeps documents where a limit for them is set).
  const head = new Uint8Array(await blob.slice(0, 5).arrayBuffer());
  if (String.fromCharCode(...head) === '%PDF-') {
    const ref = await digest(blob);
    kept.set(ref, { blob, mime: 'application/pdf' });
    progress?.(1);
    return { ref, mime: 'application/pdf', size: blob.size };
  }
  if (blob.size > MAX_IMAGE_BYTES) throw new DemoUploadError(413, 'attachment: image too large');
  const kind = await sniffBlob(blob);
  if (kind === 'heic') throw new DemoUploadError(415, 'attachment: HEIC is not accepted; send the photo as JPEG');
  if (!kind) throw new DemoUploadError(415, 'attachment: not a JPEG, PNG or WebP image');
  for (const share of [0.2, 0.45, 0.7, 0.9]) {
    progress?.(share);
    await new Promise((r) => setTimeout(r, 140));
  }
  const ref = await digest(blob);
  kept.set(ref, { blob, mime: kind });
  progress?.(1);
  return { ref, mime: kind, size: blob.size };
}

async function digest(blob: Blob): Promise<string> {
  return sha256Hex(new Uint8Array(await blob.arrayBuffer()));
}

/**
 * SHA-256 of some bytes as hex. WebCrypto where the page has it; `crypto.subtle` exists only in a
 * secure context, and the web build opened from a daemon on the LAN (http://192.168.…) is not one —
 * which is where the demo once failed every upload on an iPhone. So the digest is computed by hand
 * there: a demo's photos are a few MB, a few tens of ms.
 */
export async function sha256Hex(data: Uint8Array): Promise<string> {
  const hex = (b: Uint8Array): string => Array.from(b, (x) => x.toString(16).padStart(2, '0')).join('');
  if (globalThis.crypto?.subtle) {
    return hex(new Uint8Array(await crypto.subtle.digest('SHA-256', data as Uint8Array<ArrayBuffer>)));
  }
  return hex(sha256(data));
}

const K = new Uint32Array([
  0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5, 0xd807aa98,
  0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174, 0xe49b69c1, 0xefbe4786,
  0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da, 0x983e5152, 0xa831c66d, 0xb00327c8,
  0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967, 0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13,
  0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85, 0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819,
  0xd6990624, 0xf40e3585, 0x106aa070, 0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a,
  0x5b9cca4f, 0x682e6ff3, 0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7,
  0xc67178f2,
]);

/** SHA-256 (FIPS 180-4), for when WebCrypto is not there. */
function sha256(data: Uint8Array): Uint8Array {
  const bitLen = data.length * 8;
  const padded = new Uint8Array(((data.length + 9 + 63) >> 6) << 6);
  padded.set(data);
  padded[data.length] = 0x80;
  const view = new DataView(padded.buffer);
  view.setUint32(padded.length - 8, Math.floor(bitLen / 2 ** 32));
  view.setUint32(padded.length - 4, bitLen >>> 0);
  const h = new Uint32Array([
    0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a, 0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19,
  ]);
  const w = new Uint32Array(64);
  const rotr = (x: number, n: number): number => (x >>> n) | (x << (32 - n));
  for (let off = 0; off < padded.length; off += 64) {
    for (let i = 0; i < 16; i++) w[i] = view.getUint32(off + i * 4);
    for (let i = 16; i < 64; i++) {
      const s0 = rotr(w[i - 15], 7) ^ rotr(w[i - 15], 18) ^ (w[i - 15] >>> 3);
      const s1 = rotr(w[i - 2], 17) ^ rotr(w[i - 2], 19) ^ (w[i - 2] >>> 10);
      w[i] = (w[i - 16] + s0 + w[i - 7] + s1) >>> 0;
    }
    let [a, b, c, d, e, f, g, hh] = h;
    for (let i = 0; i < 64; i++) {
      const t1 = (hh + (rotr(e, 6) ^ rotr(e, 11) ^ rotr(e, 25)) + ((e & f) ^ (~e & g)) + K[i] + w[i]) >>> 0;
      const t2 = ((rotr(a, 2) ^ rotr(a, 13) ^ rotr(a, 22)) + ((a & b) ^ (a & c) ^ (b & c))) >>> 0;
      hh = g;
      g = f;
      f = e;
      e = (d + t1) >>> 0;
      d = c;
      c = b;
      b = a;
      a = (t1 + t2) >>> 0;
    }
    h[0] += a;
    h[1] += b;
    h[2] += c;
    h[3] += d;
    h[4] += e;
    h[5] += f;
    h[6] += g;
    h[7] += hh;
  }
  const out = new Uint8Array(32);
  const ov = new DataView(out.buffer);
  for (let i = 0; i < 8; i++) ov.setUint32(i * 4, h[i]);
  return out;
}

/** Keep a file the demo starts with (a work item's pictures), under a ref of its own. */
export function demoKeep(ref: string, blob: Blob, mime: string): void {
  kept.set(ref, { blob, mime });
}

/** A file the demo kept, or null — as `GET /attachments/{ws}/{ref}` would answer 404. */
export function demoFile(ref: string): Blob | null {
  return kept.get(ref)?.blob ?? null;
}

/** A submit's refs as the images its message carries; a ref the demo never kept, or one of a
    recording, is dropped, as the daemon refuses it. */
export function demoImages(refs: readonly string[] | undefined): Image[] {
  return (refs ?? []).flatMap((ref) => {
    const k = kept.get(ref);
    return k && k.mime.startsWith('image/') ? [{ ref, mime: k.mime }] : [];
  });
}

/** A submit's voice note as its message carries it, or null for a ref that is not a kept recording. */
export function demoAudio(note: { ref: string; durationMs: number } | undefined): Audio | null {
  const k = note && kept.get(note.ref);
  return k && k.mime.startsWith('audio/') ? { ref: note.ref, mime: k.mime, durationMs: note.durationMs } : null;
}

/** Settings of chats that do not exist yet: a chat may be configured before its first message. */
const pending = new Map<string, { model: string; effort: Effort }>();

/** The preset a chat that does not exist yet was configured with, '' for none. */
export function demoPendingModel(id: string): string {
  return pending.get(id)?.model ?? '';
}

export function chatMediaDomain(ctx: DemoContext): DemoDomain {
  function configure(id: string, model: string, effort: Effort): void {
    const chat = ctx.chats.find((c) => c.meta.id === id);
    if (chat) chat.meta = { ...chat.meta, model, effort };
    else pending.set(id, { model, effort });
    ctx.soon({ type: 'chat.configured', ws: ctx.ws, kind: 'user', id, model, effort });
  }

  /** Settle what was configured before a chat existed onto it, once it does. */
  function settle(): void {
    for (const [id, s] of pending) {
      const chat = ctx.chats.find((c) => c.meta.id === id);
      if (!chat) continue;
      chat.meta = { ...chat.meta, ...s };
      pending.delete(id);
    }
  }

  return {
    handle(cmd: ClientCommand) {
      settle();
      switch (cmd.cmd) {
        case 'model.list':
          ctx.soon({
            type: 'model.list',
            default: DEMO_DEFAULT_PRESET,
            presets: DEMO_PRESETS,
            voiceNotes: DEMO_VOICE_NOTES,
            imageModel: DEMO_IMAGE_MODEL,
          });
          return true;
        case 'chat.configure':
          if (cmd.model && !DEMO_PRESETS.some((p) => p.name === cmd.model)) {
            ctx.soon({ type: 'error', text: `unknown model preset: "${cmd.model}"` });
            return true;
          }
          configure(cmd.id, cmd.model ?? '', cmd.effort ?? '');
          return true;
      }
      return false;
    },
  };
}
