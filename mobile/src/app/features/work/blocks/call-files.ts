import {
  ChangeDetectionStrategy,
  Component,
  booleanAttribute,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import { IonModal } from '@ionic/angular/standalone';
import { LucideX } from '@lucide/angular';
import type { CallFile } from '../../../core/protocol/nocturn-protocol';
import { WorkService } from '../../../core/services/work.service';
import { NKey, NNote, NRow, NSheet, sheetOptions } from '../../../shared/ui';
import { AttachmentImage } from '../../../shared/media/attachment-image';
import { AttachmentService } from '../../../shared/media/attachment.service';
import { prepareImage } from '../../../shared/media/image-prep';
import { cancelled, pickImages, type PickSource } from '../../../shared/media/picker';
import type { FileArg } from './call-form';

/** How many files a message carries, and how many bytes together (internal/mail, the caps). */
export const MAX_FILES = 10;
export const MAX_FILE_BYTES = 10 * 1024 * 1024;

/** One file as a row shows it. */
export interface FileRow {
  /** The kind column's word: `pdf`, `img`, `txt`, `file`. */
  kind: string;
  name: string;
  /** Its type and size, and where it comes from. */
  sub: string;
  /** A kept picture to show it by. */
  preview?: string;
  /** Why it cannot go, in place of the sub-line. */
  problem?: string;
}

/** A size in bytes, short: `620 B`, `48 KB`, `1.2 MB`. */
export function sizeWord(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  const kb = bytes / 1024;
  if (kb < 1024) return `${kb < 10 ? kb.toFixed(1) : Math.round(kb)} KB`;
  const mb = kb / 1024;
  return `${mb < 10 ? mb.toFixed(1) : Math.round(mb)} MB`;
}

/** A type's word: `PDF`, `JPEG`, `CSV`, the subtype in capitals for the rest. */
function typeWord(mime: string): string {
  const base = mime.split(';')[0].trim();
  if (base === 'application/octet-stream') return 'File';
  const sub = base.split('/')[1] ?? base;
  return (sub.split('.').pop() ?? sub).split('+')[0].toUpperCase();
}

/** The kind column's word for a type, or for a name when no type is known yet. */
function kindOf(mime: string | undefined, name: string): string {
  if (mime?.startsWith('image/')) return 'img';
  if (mime === 'application/pdf') return 'pdf';
  if (mime?.startsWith('text/')) return 'txt';
  if (mime) return 'file';
  const ext = name.split('.').pop()?.toLowerCase() ?? '';
  if (['jpg', 'jpeg', 'png', 'webp', 'gif'].includes(ext)) return 'img';
  if (ext === 'pdf') return 'pdf';
  if (['txt', 'md', 'csv'].includes(ext)) return 'txt';
  return 'file';
}

/** The name a file goes under before the daemon has said: its own, or its path's last part. */
function nameOf(f: FileArg): string {
  return f.name || f.path?.split('/').pop() || 'Attachment';
}

/**
 * The rows of a call's files: what the daemon described for each (`work.files`: the name it goes out
 * under, its type by its bytes, its size, a picture to show it by), paired by place once it answered
 * for a list as long as this one; before that, or once answered, what the arguments say.
 */
export function fileRows(files: readonly FileArg[], facts: readonly CallFile[] | null): FileRow[] {
  const known = facts && facts.length === files.length ? facts : null;
  return files.map((f, i) => {
    const d = known?.[i];
    const name = d?.name || nameOf(f);
    const from = f.path ? f.path : '';
    if (d?.problem) return { kind: kindOf(d.mime, name), name, sub: from, problem: d.problem };
    const sub = d ? [typeWord(d.mime || ''), sizeWord(d.size), from].filter(Boolean).join(' · ') : from;
    return { kind: kindOf(d?.mime, name), name, sub, ...(d?.preview ? { preview: d.preview } : {}) };
  });
}

/**
 * A draft's files (a property of `format: "attachment"`), under its body: a row each, its type in the
 * kind column, its name, its type, size and where it is from in the sub-line, a picture's preview
 * under it, and a key that removes it. `Add a file` opens a sheet that takes a photo, a picture from
 * the library or a PDF from the phone, uploads it as a chat's picture is (ADR-30), and adds it by its
 * ref. Removing and adding are edits of the call, so the page's key then reads `Hold to send`.
 *
 * What each row says comes from the daemon (`work.files`), which reads every file as sending would,
 * never from the model's words. Read-only once answered: the rows of what the arguments named.
 */
@Component({
  selector: 'app-call-files',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NRow, NKey, NNote, NSheet, IonModal, AttachmentImage, LucideX],
  template: `
    <div class="files" role="list" [attr.aria-label]="label()">
      @for (r of rows(); track $index; let i = $index) {
        <n-row role="listitem" [kind]="r.kind" [name]="r.name" [sub]="r.sub">
          @if (r.problem) {
            <span below class="problem">{{ r.problem }}</span>
          }
          @if (r.preview) {
            <app-attachment-image below class="preview" [ws]="ws()" [ref]="r.preview" [alt]="r.name" />
          }
          @if (!readonly()) {
            <button n-key tone="bare" type="button" class="remove" [attr.aria-label]="'Remove ' + r.name" (click)="remove(i)">
              <svg lucideX [size]="16" aria-hidden="true" />
            </button>
          }
        </n-row>
      }
      @if (uploading()) {
        <n-row role="listitem" kind="…" name="Uploading" [sub]="uploading()" />
      }
      @if (!readonly() && files().length < max) {
        <n-row action interactive name="Add a file" (click)="adding.set(true)" />
      }
    </div>
    @if (failed(); as why) {
      <n-note tone="danger" class="why">{{ why }}</n-note>
    }

    <ion-modal
      [isOpen]="adding()"
      [handle]="sheet.handle"
      [breakpoints]="sheet.breakpoints"
      [initialBreakpoint]="sheet.initialBreakpoint"
      [cssClass]="sheet.cssClass"
      (didDismiss)="adding.set(false)"
    >
      <ng-template>
        <n-sheet heading="Add a file" label="To this mail" dismissLabel="Close" (dismiss)="adding.set(false)">
          <n-row interactive kind="img" name="Take a photo" sub="With the camera" (click)="add('camera')" />
          <n-row interactive kind="img" name="Choose a photo" sub="From the photo library" (click)="add('photos')" />
          <n-row interactive kind="pdf" name="Choose a PDF" sub="From the phone's files" (click)="add('pdf')" />
          <p class="limits">At most {{ max }} files and 10 MB together. Each goes out as what its bytes are.</p>
        </n-sheet>
      </ng-template>
    </ion-modal>
  `,
  styleUrl: './call-files.scss',
})
export class CallFiles {
  readonly files = input.required<FileArg[]>();
  /** The draft, and its workspace: what the daemon is asked about. */
  readonly item = input('');
  readonly ws = input('');
  readonly readonly = input(false, { transform: booleanAttribute });
  readonly label = input('Attachments');
  readonly changed = output<FileArg[]>();

  private readonly work = inject(WorkService);
  private readonly attachments = inject(AttachmentService);

  protected readonly max = MAX_FILES;
  protected readonly sheet = sheetOptions();
  protected readonly adding = signal(false);
  /** The file being uploaded, by name; '' when none is. */
  protected readonly uploading = signal('');
  protected readonly failed = signal<string | null>(null);

  protected readonly rows = computed(() =>
    fileRows(this.files(), this.readonly() ? null : this.work.files(this.item())),
  );

  constructor() {
    // Every list the editor holds is described again: a file removed, a file added.
    effect(() => {
      const files = this.files();
      const id = this.item();
      if (this.readonly() || !id) return;
      untracked(() => this.work.describeFiles(id, files));
    });
  }

  protected remove(i: number): void {
    this.failed.set(null);
    this.changed.emit(this.files().filter((_, k) => k !== i));
  }

  /** Take a photo, a picture or a PDF from the phone, keep it as a chat's picture is kept, and add
      it by its ref under the name it had. */
  protected async add(source: PickSource | 'pdf'): Promise<void> {
    this.adding.set(false);
    this.failed.set(null);
    const ws = this.ws();
    if (!ws) return;
    let picked: Blob[];
    try {
      picked = source === 'pdf' ? await pickPdf() : await pickImages(source, 1);
    } catch (err) {
      if (!cancelled(err)) this.failed.set('The picture could not be taken.');
      return;
    }
    const blob = picked[0];
    if (!blob) return;
    const name = blob instanceof File ? blob.name : source === 'pdf' ? 'document.pdf' : 'photo.jpg';
    this.uploading.set(name);
    try {
      const prepared = source === 'pdf' ? { blob, mime: 'application/pdf' } : await prepareImage(blob);
      const body = prepared.blob;
      if (body.size > MAX_FILE_BYTES) throw new Error(`${name} is larger than the 10 MB a mail carries.`);
      const kept = await this.attachments.upload(ws, body).done;
      this.attachments.prime(ws, kept.ref, body);
      this.changed.emit([...this.files(), { ref: kept.ref, name: withExtension(name, kept.mime || prepared.mime) }]);
    } catch (err) {
      this.failed.set(err instanceof Error ? err.message : 'The file could not be added.');
    } finally {
      this.uploading.set('');
    }
  }
}

/** The extension each kept type goes out with. */
const EXTENSIONS: Record<string, string> = {
  'image/jpeg': '.jpg',
  'image/png': '.png',
  'image/webp': '.webp',
  'application/pdf': '.pdf',
};

/** A name whose extension says what the bytes are: a HEIC photo converted on the phone is a JPEG. */
function withExtension(name: string, mime: string): string {
  const ext = EXTENSIONS[mime];
  if (!ext || name.toLowerCase().endsWith(ext) || (ext === '.jpg' && /\.jpeg$/i.test(name))) return name;
  return name.replace(/\.[^.]*$/, '') + ext;
}

/** A PDF from the device's files; empty when the dialog is closed. */
function pickPdf(): Promise<File[]> {
  return new Promise((resolve) => {
    const input = document.createElement('input');
    input.type = 'file';
    input.accept = 'application/pdf';
    input.addEventListener('change', () => resolve(Array.from(input.files ?? [])), { once: true });
    input.addEventListener('cancel', () => resolve([]), { once: true });
    input.click();
  });
}
