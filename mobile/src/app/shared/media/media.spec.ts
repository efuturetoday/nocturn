import { describe, expect, it } from 'vitest';
import { MAX_IMAGE_BYTES, perMessageLimit, sniffImage } from './image-kind';
import { fitWithin, prepPlan } from './image-prep';
import { mediaLayout } from './message-media';
import { afterRemoval, pinch, pullOutcome, savedName, CLOSE_PULL } from './viewer';
import { failureText } from './pending-attachments';
import { PrepError } from './image-prep';
import { AttachmentError } from './attachment.service';
import { refusal } from './attachment.service';
import { sniffAudio } from './audio-kind';

const bytes = (...parts: (number[] | string)[]): Uint8Array =>
  new Uint8Array(parts.flatMap((p) => (typeof p === 'string' ? [...p].map((c) => c.charCodeAt(0)) : p)));

describe('sniffing an image as the daemon does', () => {
  it('names JPEG, PNG and WebP by their first bytes', () => {
    expect(sniffImage(bytes([0xff, 0xd8, 0xff, 0xe0]))).toBe('image/jpeg');
    expect(sniffImage(bytes('\x89PNG\r\n\x1a\n'))).toBe('image/png');
    expect(sniffImage(bytes('RIFF', [0, 0, 0, 0], 'WEBP'))).toBe('image/webp');
  });

  it('tells HEIC apart from what is not an image at all', () => {
    expect(sniffImage(bytes([0, 0, 0, 24], 'ftypheic'))).toBe('heic');
    expect(sniffImage(bytes([0, 0, 0, 24], 'ftypmif1'))).toBe('heic');
    expect(sniffImage(bytes([0, 0, 0, 24], 'ftypisom'))).toBeNull();
    expect(sniffImage(bytes('GIF89a'))).toBeNull();
  });
});

describe('preparing a pick for upload', () => {
  it('sends a kept type within the limit as it is, and re-encodes HEIC, the oversized and the rest', () => {
    expect(prepPlan('image/jpeg', 1000)).toBe('keep');
    expect(prepPlan('image/png', MAX_IMAGE_BYTES)).toBe('keep');
    expect(prepPlan('image/jpeg', MAX_IMAGE_BYTES + 1)).toBe('reencode');
    expect(prepPlan('heic', 1000)).toBe('reencode');
    expect(prepPlan(null, 1000)).toBe('reencode');
  });

  it('scales the longest side down to the bound and never up', () => {
    expect(fitWithin(6000, 4000, 3000)).toEqual({ width: 3000, height: 2000 });
    expect(fitWithin(3000, 6000, 3000)).toEqual({ width: 1500, height: 3000 });
    expect(fitWithin(800, 600, 3000)).toEqual({ width: 800, height: 600 });
  });

  it('reads the per-message limit out of the daemon’s refusal', () => {
    expect(perMessageLimit('a message carries at most 6 images, got 7')).toBe(6);
    expect(perMessageLimit('bad chat id')).toBeNull();
  });

  it('words an upload refusal by its status', () => {
    expect(refusal(413, 'attachment: image too large').message).toMatch(/up to 10 MB/);
    expect(refusal(415, 'attachment: HEIC is not accepted; send the photo as JPEG').message).toMatch(/HEIC/);
    expect(refusal(415, 'attachment: not a JPEG, PNG or WebP image').message).toMatch(/JPEG, PNG or WebP/);
    expect(refusal(404, 'this daemon keeps no images').message).toMatch(/keeps no pictures/);
  });
});

describe('a message’s pictures', () => {
  it('lays one alone, two side by side and more as a grid', () => {
    expect(mediaLayout(1)).toBe('one');
    expect(mediaLayout(2)).toBe('two');
    expect(mediaLayout(3)).toBe('grid');
    expect(mediaLayout(7)).toBe('grid');
  });

  it('zooms with two fingers within its bounds, and closes past the pull', () => {
    const rest = { scale: 1, x: 0, y: 0 };
    expect(pinch(rest, 100, 200).scale).toBe(2);
    expect(pinch(rest, 100, 10_000).scale).toBe(5);
    expect(pullOutcome(CLOSE_PULL + 1)).toBe('close');
    expect(pullOutcome(CLOSE_PULL - 1)).toBe('rest');
  });
});

describe('a voice note’s recording', () => {
  it('is named by its container as the daemon names it', () => {
    expect(sniffAudio(bytes([0x1a, 0x45, 0xdf, 0xa3, 0x9f, 0x42, 0x82, 0x84], 'webm'))).toBe('audio/webm');
    expect(sniffAudio(bytes('OggS', new Array(24).fill(0), 'OpusHead'))).toBe('audio/ogg');
    expect(sniffAudio(bytes([0, 0, 0, 28], 'ftypiso5'))).toBe('audio/mp4');
    expect(sniffAudio(bytes([0xff, 0xf1, 0x50]))).toBe('audio/aac');
    expect(sniffAudio(bytes('RIFF', [0, 0, 0, 0], 'WAVE'))).toBe('audio/wav');
    expect(sniffAudio(bytes([0xff, 0xd8, 0xff]))).toBeNull(); // a JPEG
    expect(sniffAudio(bytes([0x1a, 0x45, 0xdf, 0xa3, 0x9f, 0x42, 0x82, 0x88], 'matroska'))).toBeNull();
  });

  it('is refused in words about voice notes', () => {
    expect(refusal(503, 'voice notes are off', null, 'audio').message).toMatch(/off on this server/);
    expect(refusal(422, 'no words were heard', null, 'audio').message).toMatch(/No words were heard/);
    expect(refusal(502, 'the recording could not be transcribed: quota\n', null, 'audio').message).toMatch(
      /could not be written down\. the recording could not be transcribed: quota$/,
    );
    expect(refusal(413, '', null, 'audio').message).toMatch(/up to 8 MB/);
  });
});

describe('the tray before sending', () => {
  it('shows the next picture when one is removed in the viewer, and the new last at the end', () => {
    const slides = [{ id: 'a' }, { id: 'b' }, { id: 'c' }];
    expect(afterRemoval(slides, 'b', 1)).toEqual({ slides: [{ id: 'a' }, { id: 'c' }], index: 1 });
    expect(afterRemoval(slides, 'c', 2)).toEqual({ slides: [{ id: 'a' }, { id: 'b' }], index: 1 });
    expect(afterRemoval([{ id: 'a' }], 'a', 0).slides).toEqual([]);
  });

  it('says what went wrong in the owner’s words, never a browser’s', () => {
    expect(failureText(new PrepError('This picture is too large to send, even made smaller.'))).toMatch(/too large/);
    expect(failureText(new AttachmentError('Could not reach homelab.'))).toBe('Could not reach homelab.');
    const quiet = console.warn;
    console.warn = () => undefined;
    try {
      expect(failureText(new TypeError("undefined is not an object (evaluating 'crypto.subtle.digest')"))).toMatch(
        /could not get the picture ready/,
      );
    } finally {
      console.warn = quiet;
    }
  });
});

describe('saving a picture from the viewer', () => {
  it('names the file by the start of its ref and its type', () => {
    const ref = 'ab12cd34ef56' + '0'.repeat(52);
    expect(savedName({ id: ref, ref }, 'image/png')).toBe('nocturn-ab12cd34ef56.png');
    expect(savedName({ id: ref, ref }, 'image/jpeg')).toBe('nocturn-ab12cd34ef56.jpg');
    expect(savedName({ id: ref, ref }, 'image/webp')).toBe('nocturn-ab12cd34ef56.webp');
  });
});
