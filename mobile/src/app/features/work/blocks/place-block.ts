import { ChangeDetectionStrategy, Component } from '@angular/core';
import { WorkBlockBase, type WorkBlockKind } from './work-block';

/** `place`: the item's place, on a line of its own. */
@Component({
  selector: 'app-work-place-block',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `<p class="place"><span class="cap">Place</span> {{ item().place }}</p>`,
  styleUrl: './place-block.scss',
})
export class PlaceBlock extends WorkBlockBase {}

export const PLACE_BLOCK: WorkBlockKind = {
  component: PlaceBlock,
  has: (item) => !!item.place?.trim(),
  headed: true,
};
