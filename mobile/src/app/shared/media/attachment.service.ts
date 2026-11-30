import { Injectable, inject } from '@angular/core';
import type { Attachment } from '../../core/protocol/nocturn-protocol';
import { ConnectionService } from '../../core/services/connection.service';
import { AuthService } from '../../core/services/auth.service';
import { httpBase } from '../../core/util/daemon-url';
import { isDemoUrl } from '../../core/demo/is-demo';
import { DemoUploadError, demoFile, demoUpload } from '../../core/demo/data/chat-media';
import { demoPainting } from '../../core/demo/data/pictures';
import { serverName } from '../ui';

/** How many fetched images stay in memory, newest kept. A transcript scrolled back and forth shows
    the same few again; a chat of fifty photos is not held whole. */
const CACHE_SIZE = 48;

/** An upload or a fetch that failed, in the owner's words. `status` is the HTTP status, 0 for none. */
export class AttachmentError extends Error {
  constructor(
    message: string,
    readonly status = 0,
  ) {
    super(message);
  }
}

/** What an upload is: a picture, or a voice note's recording. It decides how a refusal is worded. */
export type UploadKind = 'image' | 'audio';

/** An upload under way: its outcome, and a way to stop it (the tray's remove mark). */
export interface Upload {
  done: Promise<Attachment>;
  abort(): void;
}

/**
 * Images and voice notes over HTTP, beside the socket (ADR-30, ADR-31): `POST /attachments/{ws}`
 * keeps one and answers its ref (a recording's with the words the server heard in it), `GET
 * /attachments/{ws}/{ref}` returns it. Both carry the device's bearer in the Authorization header and
 * never in the URL, which is why a file is fetched as bytes and shown or played through a blob URL
 * rather than pointed at by an `<img src>` or an `<audio src>`.
 *
 * The demo has no host: the same calls go to its in-app store (`core/demo/data/chat-media.ts`).
 *
 * Fetched images are kept by ref (a ref names its bytes, so it never goes stale); a component makes
 * its own object URL from the blob and revokes it when it goes.
 */
@Injectable({ providedIn: 'root' })
export class AttachmentService {
  private readonly conn = inject(ConnectionService);
  private readonly auth = inject(AuthService);
  private readonly cache = new Map<string, Promise<Blob>>();

  /** Upload one image or recording to a workspace. `progress` gets the share sent, 0 to 1. A recording
      is written down by the server when `transcribe` (for a model that hears no audio, ADR-31). */
  upload(
    ws: string,
    blob: Blob,
    progress?: (share: number) => void,
    kind: UploadKind = 'image',
    transcribe = false,
  ): Upload {
    const url = this.conn.currentUrl();
    if (isDemoUrl(url)) {
      let aborted = false;
      const done = demoUpload(blob, (s) => !aborted && progress?.(s), transcribe).catch((err: unknown) => {
        throw err instanceof DemoUploadError ? refusal(err.status, err.message, null, kind) : err;
      });
      return {
        done: done.then((a) => (aborted ? Promise.reject(new AttachmentError('Removed.')) : a)),
        abort: () => (aborted = true),
      };
    }
    const xhr = new XMLHttpRequest();
    const done = (async () => {
      if (!url) throw new AttachmentError('Not connected to a server.');
      const bearer = await this.auth.bearerFor(url);
      if (!bearer) throw new AttachmentError('This phone is not paired with ' + serverName(url) + '.', 401);
      return new Promise<Attachment>((resolve, reject) => {
        xhr.open('POST', `${httpBase(url)}/attachments/${encodeURIComponent(ws)}${transcribe ? '?transcribe=1' : ''}`);
        xhr.setRequestHeader('Authorization', `Bearer ${bearer}`);
        xhr.setRequestHeader('Content-Type', blob.type || 'application/octet-stream');
        xhr.upload.onprogress = (e) => e.lengthComputable && progress?.(e.loaded / e.total);
        xhr.onload = () => {
          if (xhr.status === 201) {
            try {
              resolve(JSON.parse(xhr.responseText) as Attachment);
            } catch {
              reject(new AttachmentError('The server answered something that is not a file reference.'));
            }
            return;
          }
          reject(refusal(xhr.status, xhr.responseText, url, kind));
        };
        xhr.onerror = () => reject(new AttachmentError(`Could not reach ${serverName(url)}.`));
        xhr.onabort = () => reject(new AttachmentError('Removed.'));
        xhr.send(blob);
      });
    })();
    return { done, abort: () => xhr.abort() };
  }

  /** A kept file's bytes (a picture, a recording), fetched once per ref. */
  file(ws: string, ref: string): Promise<Blob> {
    const key = `${ws}/${ref}`;
    let hit = this.cache.get(key);
    if (hit) {
      this.cache.delete(key);
    } else {
      hit = this.fetch(ws, ref);
      hit.catch(() => this.cache.delete(key));
    }
    this.cache.set(key, hit);
    while (this.cache.size > CACHE_SIZE) this.cache.delete(this.cache.keys().next().value!);
    return hit;
  }

  /** Remember the bytes of a file just uploaded, so the message that sends it shows or plays it
      without fetching back what this phone already holds. */
  prime(ws: string, ref: string, blob: Blob): void {
    this.cache.set(`${ws}/${ref}`, Promise.resolve(blob));
  }

  private async fetch(ws: string, ref: string): Promise<Blob> {
    const url = this.conn.currentUrl();
    if (isDemoUrl(url)) {
      const blob = demoFile(ref) ?? (await demoPainting(ref));
      if (!blob) throw new AttachmentError('This file is no longer on the server.', 404);
      return blob;
    }
    if (!url) throw new AttachmentError('Not connected to a server.');
    const bearer = await this.auth.bearerFor(url);
    if (!bearer) throw new AttachmentError('This phone is not paired with ' + serverName(url) + '.', 401);
    let res: Response;
    try {
      res = await fetch(`${httpBase(url)}/attachments/${encodeURIComponent(ws)}/${encodeURIComponent(ref)}`, {
        headers: { Authorization: `Bearer ${bearer}` },
      });
    } catch {
      throw new AttachmentError(`Could not reach ${serverName(url)}.`);
    }
    if (!res.ok) {
      throw new AttachmentError(
        res.status === 404 ? 'This file is no longer on the server.' : 'Could not load the file.',
        res.status,
      );
    }
    return res.blob();
  }
}

/** An upload's refusal in the owner's words, from the daemon's status. */
export function refusal(
  status: number,
  text: string,
  url?: string | null,
  kind: UploadKind = 'image',
): AttachmentError {
  if (kind === 'audio') return audioRefusal(status, text, url);
  switch (status) {
    case 413:
      return new AttachmentError('Too large: the server takes pictures up to 10 MB.', status);
    case 415:
      return new AttachmentError(
        /HEIC/i.test(text) ? 'HEIC photos are not accepted. Send it as JPEG.' : 'Not a JPEG, PNG or WebP picture.',
        status,
      );
    case 401:
      return new AttachmentError(`This phone is not paired with ${serverName(url ?? null)} any more.`, status);
    case 404:
      return new AttachmentError(
        /keeps no images/.test(text) ? 'This server keeps no pictures.' : 'This workspace is not on the server.',
        status,
      );
    default:
      return new AttachmentError('The server could not keep the picture.', status);
  }
}

/** A voice note's refusal in the owner's words. The daemon's own sentence is kept where it says what
    went wrong with the recording (502: the transcriber's answer; 422: nothing heard). */
function audioRefusal(status: number, text: string, url?: string | null): AttachmentError {
  switch (status) {
    case 413:
      return new AttachmentError('Too long: the server takes voice notes up to 8 MB.', status);
    case 415:
      return new AttachmentError('This recording is not one the server takes.', status);
    case 422:
      return new AttachmentError('No words were heard in the voice note.', status);
    case 502:
      return new AttachmentError(`The voice note could not be written down. ${firstLine(text)}`.trim(), status);
    case 503:
      return new AttachmentError('Voice notes are off on this server.', status);
    case 401:
      return new AttachmentError(`This phone is not paired with ${serverName(url ?? null)} any more.`, status);
    case 404:
      return new AttachmentError(
        /keeps no images/.test(text) ? 'This server keeps no voice notes.' : 'This workspace is not on the server.',
        status,
      );
    default:
      return new AttachmentError('The server could not keep the voice note.', status);
  }
}

function firstLine(text: string): string {
  return text.split('\n')[0].trim();
}
