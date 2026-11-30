import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import type { WorkAttachment, WorkItem, WorkType } from '../../../core/protocol/nocturn-protocol';
import { NKey } from '../../../shared/ui';
import { AttachmentService } from '../../../shared/media/attachment.service';
import { VoiceNoteComponent } from '../../../shared/conversation/voice-note';
import { isImage } from './images-block';
import { WorkBlockBase, type WorkBlockKind } from './work-block';

export function isAudio(a: WorkAttachment): boolean {
  return a.mime.startsWith('audio/');
}

/** What an attachments block shows: what no images block of the layout shows already. */
export function filesOf(item: WorkItem, type: WorkType | undefined): WorkAttachment[] {
  const shown = type?.layout.some((b) => b.block === 'images' && !b.path) ?? false;
  return item.attachments.filter((a) => !(shown && isImage(a)));
}

/** `attachments`: the item's files no images block shows; a recording plays in place, a document
    opens in the browser's own viewer. */
@Component({
  selector: 'app-work-attachments-block',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NKey, VoiceNoteComponent],
  template: `
    <div class="files">
      @for (f of files(); track f.ref) {
        @if (audio(f)) {
          <app-voice-note [audio]="{ ref: f.ref, mime: f.mime, durationMs: f.durationMs ?? 0 }" [ws]="ws()" />
        } @else {
          <div class="file">
            <span class="kind">{{ ext(f) }}</span>
            <span class="name">{{ f.name || f.ref.slice(0, 12) }}</span>
            <button n-key type="button" (click)="openFile(f)">Open</button>
          </div>
        }
      }
    </div>
  `,
  styleUrl: './attachments-block.scss',
})
export class AttachmentsBlock extends WorkBlockBase {
  private readonly attachments = inject(AttachmentService);

  protected readonly files = computed(() => filesOf(this.item(), this.type()));

  protected audio(f: WorkAttachment): boolean {
    return isAudio(f);
  }
  protected ext(f: WorkAttachment): string {
    return f.mime === 'application/pdf' ? 'pdf' : (f.mime.split('/')[1] ?? 'file').slice(0, 4);
  }

  /** A document opens in the browser's own viewer, from its bytes fetched with the bearer. */
  protected async openFile(f: WorkAttachment): Promise<void> {
    const blob = await this.attachments.file(this.ws(), f.ref);
    const url = URL.createObjectURL(blob);
    window.open(url, '_blank', 'noopener');
    setTimeout(() => URL.revokeObjectURL(url), 60_000);
  }
}

export const ATTACHMENTS_BLOCK: WorkBlockKind = {
  component: AttachmentsBlock,
  has: (item, type) => filesOf(item, type).length > 0,
  headed: true,
};
