import { Injectable, computed, inject, signal, type OnDestroy } from '@angular/core';
import type { Image } from '../../core/protocol/nocturn-protocol';
import { ConnectionService } from '../../core/services/connection.service';
import { WorkspaceService } from '../../core/services/workspace.service';
import { AttachmentError, AttachmentService, type Upload } from './attachment.service';
import { MAX_IMAGES_PER_MESSAGE, perMessageLimit } from './image-kind';
import { PrepError, prepareImage } from './image-prep';
import type { TrayItem } from '../composer/tray';

interface Entry extends TrayItem {
  source: Blob;
  prepared?: Blob;
  upload?: Upload;
  image?: Image;
}

let next = 0;

/**
 * The pictures picked for the message being written: each is prepared on the device (HEIC to JPEG,
 * `image-prep.ts`), uploaded at once, and waits in the tray until the message is sent with their
 * refs. Provided per page: the start page and a chat each have their own draft.
 *
 * At most `limit` per message, the daemon's default until a submit is refused with another number.
 */
@Injectable()
export class PendingAttachments implements OnDestroy {
  private readonly service = inject(AttachmentService);
  private readonly workspaces = inject(WorkspaceService);
  private readonly conn = inject(ConnectionService);

  private readonly entries = signal<Entry[]>([]);
  private readonly offEvent: () => void;

  readonly limit = signal(MAX_IMAGES_PER_MESSAGE);
  readonly items = computed<TrayItem[]>(() =>
    this.entries().map(({ id, url, state, progress, error }) => ({ id, url, state, progress, error })),
  );
  readonly count = computed(() => this.entries().length);
  /** Room left in this message. */
  readonly room = computed(() => Math.max(0, this.limit() - this.entries().length));
  /** Something is still on its way: the message waits for it. */
  readonly busy = computed(() => this.entries().some((e) => e.state === 'preparing' || e.state === 'uploading'));
  readonly failed = computed(() => this.entries().some((e) => e.state === 'failed'));
  /** What went wrong with the first picture that failed, in the owner's words. */
  readonly failure = computed(() => this.entries().find((e) => e.state === 'failed')?.error ?? null);
  /** Every picture is uploaded and none failed: what a message may be sent with. */
  readonly ready = computed(() => !this.busy() && !this.failed());
  /** Why the last pick did not all go in. */
  readonly refused = signal<string | null>(null);

  constructor() {
    this.offEvent = this.conn.onEvent((e) => {
      if (e.type !== 'error') return;
      const limit = perMessageLimit(e.text);
      if (limit) this.limit.set(limit);
    });
  }

  ngOnDestroy(): void {
    this.offEvent();
    for (const e of this.entries()) this.drop(e);
  }

  /** Put picked pictures in the tray and start each on its way. Beyond the limit is refused. */
  add(files: readonly Blob[]): void {
    const room = this.room();
    const taken = files.slice(0, room);
    this.refused.set(
      files.length > room ? `At most ${this.limit()} pictures in one message. ${files.length - room} left out.` : null,
    );
    for (const source of taken) {
      const entry: Entry = {
        id: `p${++next}`,
        url: URL.createObjectURL(source),
        state: 'preparing',
        progress: 0,
        source,
      };
      this.entries.update((es) => [...es, entry]);
      void this.send(entry.id);
    }
  }

  /** Put a picture the daemon already keeps in the tray — one of the chat's, to be changed (Edit
      this): nothing is uploaded, its ref is what goes. A picture already in the tray, or one over the
      limit, is not added again. */
  async addKept(ws: string, image: Image): Promise<void> {
    if (this.entries().some((e) => e.image?.ref === image.ref)) return;
    if (this.room() <= 0) {
      this.refused.set(`At most ${this.limit()} pictures in one message.`);
      return;
    }
    const id = `p${++next}`;
    try {
      const blob = await this.service.file(ws, image.ref);
      if (this.room() <= 0 || this.entries().some((e) => e.image?.ref === image.ref)) return;
      const url = URL.createObjectURL(blob);
      this.entries.update((es) => [
        ...es,
        { id, url, state: 'ready', progress: 1, source: blob, prepared: blob, image },
      ]);
      this.refused.set(null);
    } catch {
      this.refused.set('That picture is not available any more.');
    }
  }

  remove(id: string): void {
    const entry = this.entries().find((e) => e.id === id);
    if (!entry) return;
    this.drop(entry);
    this.entries.update((es) => es.filter((e) => e.id !== id));
    this.refused.set(null);
  }

  retry(id: string): void {
    const entry = this.entries().find((e) => e.id === id);
    if (entry?.state === 'failed') void this.send(id);
  }

  /** The uploaded pictures, for a submit, and an empty tray. Their bytes stay known to the
      AttachmentService so the sent message shows them at once. */
  take(): Image[] {
    const ws = this.workspaces.active();
    const images: Image[] = [];
    for (const e of this.entries()) {
      if (!e.image) continue;
      images.push(e.image);
      if (ws) this.service.prime(ws, e.image.ref, e.prepared ?? e.source);
    }
    this.clear();
    return images;
  }

  clear(): void {
    for (const e of this.entries()) this.drop(e);
    this.entries.set([]);
    this.refused.set(null);
  }

  private async send(id: string): Promise<void> {
    const ws = this.workspaces.active();
    this.patch(id, { state: 'preparing', progress: 0, error: undefined });
    const entry = this.entries().find((e) => e.id === id);
    if (!entry) return;
    try {
      if (!ws) throw new PrepError('No workspace is selected.');
      if (!entry.prepared) {
        const prepared = await prepareImage(entry.source);
        if (!this.has(id)) return;
        // A converted HEIC is the first version a browser that cannot show HEIC can draw.
        if (prepared.blob !== entry.source) {
          URL.revokeObjectURL(entry.url);
          this.patch(id, { prepared: prepared.blob, url: URL.createObjectURL(prepared.blob) });
        } else {
          this.patch(id, { prepared: prepared.blob });
        }
      }
      const blob = this.entries().find((e) => e.id === id)?.prepared;
      if (!blob) return;
      const upload = this.service.upload(ws, blob, (share) => this.patch(id, { progress: share }));
      this.patch(id, { state: 'uploading', upload });
      const kept = await upload.done;
      if (!this.has(id)) return;
      this.patch(id, { state: 'ready', progress: 1, image: { ref: kept.ref, mime: kept.mime }, upload: undefined });
    } catch (err) {
      if (!this.has(id)) return;
      this.patch(id, { state: 'failed', error: failureText(err), upload: undefined });
    }
  }

  private has(id: string): boolean {
    return this.entries().some((e) => e.id === id);
  }

  private patch(id: string, change: Partial<Entry>): void {
    this.entries.update((es) => es.map((e) => (e.id === id ? { ...e, ...change } : e)));
  }

  private drop(entry: Entry): void {
    entry.upload?.abort();
    URL.revokeObjectURL(entry.url);
  }
}

/**
 * What a failed picture says. The app's own errors are written for the owner; anything else is a
 * browser's message ("undefined is not an object (evaluating 'crypto.subtle.digest')"), which says
 * nothing to the owner — it goes to the console and the tray says what happened instead.
 */
export function failureText(err: unknown): string {
  if (err instanceof PrepError || err instanceof AttachmentError) return err.message;
  console.warn('picture failed', err);
  return 'This phone could not get the picture ready. Try again, or choose another.';
}
