import { ChangeDetectionStrategy, Component, computed } from '@angular/core';
import type { WorkBlock, WorkItem } from '../../../core/protocol/nocturn-protocol';
import { MarkdownComponent } from '../../../shared/markdown';
import { lookup } from './data';
import { WorkBlockBase, type WorkBlockKind } from './work-block';

/** The text a markdown block shows: the string at its path, or the item's body without one. */
export function markdownOf(item: WorkItem, entry: WorkBlock): string {
  if (!entry.path) return item.body ?? '';
  const v = lookup(item.data, entry.path);
  return typeof v === 'string' ? v : '';
}

/** `markdown`: the text at its path, or the item's body, as markdown. */
@Component({
  selector: 'app-work-markdown-block',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [MarkdownComponent],
  template: `<app-markdown class="md" [text]="text()" />`,
  styleUrl: './markdown-block.scss',
})
export class MarkdownBlock extends WorkBlockBase {
  protected readonly text = computed(() => markdownOf(this.item(), this.entry()));
}

export const MARKDOWN_BLOCK: WorkBlockKind = {
  component: MarkdownBlock,
  has: (item, _type, entry) => !!markdownOf(item, entry).trim(),
  headed: true,
};
