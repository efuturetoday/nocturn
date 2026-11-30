import { ChangeDetectionStrategy, Component, computed } from '@angular/core';
import type { WorkAttachment, WorkBlock, WorkItem } from '../../../core/protocol/nocturn-protocol';
import { MessageMedia } from '../../../shared/media/message-media';
import { stringsAt } from './data';
import { WorkBlockBase, type WorkBlockKind } from './work-block';

export function isImage(a: WorkAttachment): boolean {
  return a.mime.startsWith('image/');
}

/** The images an images block shows: the refs at its path, or the item's own image attachments. */
export function imagesOf(item: WorkItem, entry: WorkBlock): { ref: string; mime: string }[] {
  if (entry.path) {
    return stringsAt(item.data, entry.path).map((ref) => ({ ref, mime: 'image/*' }));
  }
  return item.attachments.filter(isImage);
}

/** `images`: pictures that span the column; a recipe's dish is the first thing seen. */
@Component({
  selector: 'app-work-images-block',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [MessageMedia],
  template: `<app-message-media class="images" [images]="images()" [ws]="ws()" />`,
  styleUrl: './images-block.scss',
})
export class ImagesBlock extends WorkBlockBase {
  protected readonly images = computed(() => imagesOf(this.item(), this.entry()));
}

export const IMAGES_BLOCK: WorkBlockKind = {
  component: ImagesBlock,
  has: (item, _type, entry) => imagesOf(item, entry).length > 0,
  headed: true,
};
