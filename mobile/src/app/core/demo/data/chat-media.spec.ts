import { describe, expect, it } from 'vitest';
import type { ClientCommand, ServerEvent } from '../../protocol/nocturn-protocol';
import { DemoDaemon, type DemoHost } from '../demo-daemon';
import {
  DEMO_IMAGE_MODEL,
  DEMO_PRESETS,
  DEMO_TRANSCRIPT,
  DEMO_VOICE_NOTES,
  DemoUploadError,
  demoFile,
  demoImages,
  demoUpload,
  sha256Hex,
} from './chat-media';

function daemon(): { events: ServerEvent[]; send(cmd: ClientCommand): void } {
  const events: ServerEvent[] = [];
  const queue: (() => void)[] = [];
  const host: DemoHost = { emit: (e) => events.push(e), schedule: (_ms, fn) => queue.push(fn), now: () => 0 };
  const d = new DemoDaemon(host);
  return {
    events,
    send(cmd) {
      d.handle(cmd);
      while (queue.length) queue.shift()!();
    },
  };
}

const jpeg = new Blob([new Uint8Array([0xff, 0xd8, 0xff, 0xe0, 1, 2, 3, 4, 5, 6, 7, 8])]);
const heic = new Blob([new Uint8Array([0, 0, 0, 24, ...[...'ftypheic'].map((c) => c.charCodeAt(0))])]);

describe('the demo’s pictures and models', () => {
  it('answers model.list with its presets, default and image model', () => {
    const d = daemon();
    d.send({ cmd: 'model.list' });
    expect(d.events).toContainEqual({
      type: 'model.list',
      default: 'standard',
      presets: DEMO_PRESETS,
      voiceNotes: DEMO_VOICE_NOTES,
      imageModel: DEMO_IMAGE_MODEL,
    });
  });

  it('configures a chat, one not begun yet too, and says so to every device', () => {
    const d = daemon();
    d.send({ cmd: 'chat.configure', ws: 'main', kind: 'user', id: 'abcdef012345', model: 'deep', effort: 'high' });
    expect(d.events).toContainEqual({
      type: 'chat.configured',
      ws: 'main',
      kind: 'user',
      id: 'abcdef012345',
      model: 'deep',
      effort: 'high',
    });
    d.send({ cmd: 'chat.configure', ws: 'main', kind: 'user', id: 'abcdef012345', model: 'nope' });
    expect(d.events.at(-1)).toMatchObject({ type: 'error' });
  });

  it('keeps an image by its digest and refuses HEIC as the daemon does', async () => {
    const kept = await demoUpload(jpeg);
    expect(kept.mime).toBe('image/jpeg');
    expect(kept.ref).toMatch(/^[0-9a-f]{64}$/);
    expect(demoFile(kept.ref)).toBe(jpeg);
    expect(demoImages([kept.ref, 'unknown'])).toEqual([{ ref: kept.ref, mime: 'image/jpeg' }]);
    await expect(demoUpload(heic)).rejects.toBeInstanceOf(DemoUploadError);
  });

  it('keeps a submitted message’s pictures in the transcript', async () => {
    const kept = await demoUpload(jpeg);
    const d = daemon();
    d.send({ cmd: 'chat.submit', ws: 'main', kind: 'user', id: 'fedcba987654', text: 'look', images: [kept.ref] });
    d.send({ cmd: 'chat.open', ws: 'main', kind: 'user', id: 'fedcba987654' });
    const snap = d.events.find((e) => e.type === 'chat.snapshot');
    expect(snap).toMatchObject({ inflightImages: [{ ref: kept.ref, mime: 'image/jpeg' }] });
  });

  it('keeps a recording, answers it with its transcript, and makes it a voice note', async () => {
    const opus = new Blob([new Uint8Array([...ascii('OggS'), ...new Array(24).fill(0), ...ascii('OpusHead'), 1, 2])]);
    const kept = await demoUpload(opus, undefined, true);
    expect(kept).toMatchObject({ mime: 'audio/ogg', transcript: DEMO_TRANSCRIPT });
    expect(demoImages([kept.ref])).toEqual([]); // a recording is never a picture
    const d = daemon();
    d.send({
      cmd: 'chat.submit',
      ws: 'main',
      kind: 'user',
      id: 'abab12121212',
      text: '',
      audio: { ref: kept.ref, durationMs: 4200 },
    });
    d.send({ cmd: 'chat.open', ws: 'main', kind: 'user', id: 'abab12121212' });
    const snap = d.events.find((e) => e.type === 'chat.snapshot');
    expect(snap).toMatchObject({
      inflightInput: DEMO_TRANSCRIPT,
      inflightAudio: { ref: kept.ref, mime: 'audio/ogg', durationMs: 4200 },
    });
    d.send({
      cmd: 'chat.submit',
      ws: 'main',
      kind: 'user',
      id: 'cdcd34343434',
      text: 'and',
      audio: { ref: kept.ref, durationMs: 1 },
    });
    expect(d.events.at(-1)).toMatchObject({ type: 'error', text: expect.stringMatching(/carries no text/) });
  });

  it('sends a voice note to a model that hears it as its recording alone', async () => {
    const wav = new Blob([new Uint8Array([...ascii('RIFF'), 0, 0, 0, 0, ...ascii('WAVEfmt '), 1, 2, 3])]);
    const kept = await demoUpload(wav);
    expect(kept.transcript).toBeUndefined(); // nothing written down unless asked
    const d = daemon();
    d.send({
      cmd: 'chat.submit',
      ws: 'main',
      kind: 'user',
      id: 'efef56565656',
      text: '',
      model: 'omni',
      audio: { ref: kept.ref, durationMs: 3000 },
    });
    d.send({ cmd: 'chat.open', ws: 'main', kind: 'user', id: 'efef56565656' });
    const snap = d.events.find((e) => e.type === 'chat.snapshot');
    expect(snap).toMatchObject({ inflightInput: '', inflightAudio: { ref: kept.ref, mime: 'audio/wav' } });
  });
});

function ascii(s: string): number[] {
  return [...s].map((c) => c.charCodeAt(0));
}

describe('the demo’s digest outside a secure context', () => {
  // The web build opened over the LAN (http://192.168.…) has no crypto.subtle: the iPhone's failed
  // uploads in the demo. The hand-written digest must agree with WebCrypto's.
  it('is the same SHA-256 without WebCrypto', async () => {
    const abc = new TextEncoder().encode('abc');
    const long = new Uint8Array(1000).map((_, i) => i * 7);
    const withSubtle = [await sha256Hex(abc), await sha256Hex(long)];
    Object.defineProperty(globalThis.crypto, 'subtle', { value: undefined, configurable: true });
    try {
      expect(await sha256Hex(abc)).toBe('ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad');
      expect([await sha256Hex(abc), await sha256Hex(long)]).toEqual(withSubtle);
      const kept = await demoUpload(new Blob([new Uint8Array([0xff, 0xd8, 0xff, 0xe1, 9, 9])]));
      expect(kept.ref).toMatch(/^[0-9a-f]{64}$/);
    } finally {
      delete (globalThis.crypto as { subtle?: unknown }).subtle;
    }
    expect(globalThis.crypto.subtle).toBeDefined();
  });
});
