import { ChangeDetectionStrategy, Component, computed } from '@angular/core';
import { stringsAt } from './data';
import { WorkBlockBase, type WorkBlockKind } from './work-block';

/** `links`: the URL or URLs at its path, each opening outside the app. */
@Component({
  selector: 'app-work-links-block',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ul class="links" role="list">
      @for (l of links(); track l) {
        <li><a [href]="l" target="_blank" rel="noopener noreferrer">{{ l }}</a></li>
      }
    </ul>
  `,
  styleUrl: './links-block.scss',
})
export class LinksBlock extends WorkBlockBase {
  protected readonly links = computed(() => stringsAt(this.item().data, this.entry().path));
}

export const LINKS_BLOCK: WorkBlockKind = {
  component: LinksBlock,
  has: (item, _type, entry) => stringsAt(item.data, entry.path).length > 0,
  headed: true,
};
