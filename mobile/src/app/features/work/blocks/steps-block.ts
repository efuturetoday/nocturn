import { ChangeDetectionStrategy, Component, computed } from '@angular/core';
import { stringsAt } from './data';
import { WorkBlockBase, type WorkBlockKind } from './work-block';

/** `steps`: the strings at its path, numbered. */
@Component({
  selector: 'app-work-steps-block',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ol class="steps">
      @for (s of steps(); track $index; let j = $index) {
        <li><span class="n">{{ j + 1 }}</span><span class="text">{{ s }}</span></li>
      }
    </ol>
  `,
  styleUrl: './steps-block.scss',
})
export class StepsBlock extends WorkBlockBase {
  protected readonly steps = computed(() => stringsAt(this.item().data, this.entry().path));
}

export const STEPS_BLOCK: WorkBlockKind = {
  component: StepsBlock,
  has: (item, _type, entry) => stringsAt(item.data, entry.path).length > 0,
  headed: true,
};
