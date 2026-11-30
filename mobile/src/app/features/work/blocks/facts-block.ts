import { ChangeDetectionStrategy, Component, computed } from '@angular/core';
import type { WorkBlock, WorkItem } from '../../../core/protocol/nocturn-protocol';
import { lookup } from './data';
import { WorkBlockBase, type WorkBlockKind } from './work-block';

/** A facts block's facts that have a value, as "label · value" chips read. */
export function factsOf(item: WorkItem, entry: WorkBlock): { label: string; value: string }[] {
  return (entry.facts ?? []).flatMap((f) => {
    const v = lookup(item.data, f.path);
    return typeof v === 'string' || typeof v === 'number' ? [{ label: f.label, value: String(v) }] : [];
  });
}

/** `facts`: a row of short facts between two hairlines, "TIME 35 min · YIELD 2 portions". */
@Component({
  selector: 'app-work-facts-block',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <p class="facts">
      @for (f of facts(); track f.label; let last = $last) {
        <span class="fact"><span class="cap">{{ f.label }}</span> {{ f.value }}</span>
        @if (!last) {
          <span class="dot" aria-hidden="true">·</span>
        }
      }
    </p>
  `,
  styleUrl: './facts-block.scss',
})
export class FactsBlock extends WorkBlockBase {
  protected readonly facts = computed(() => factsOf(this.item(), this.entry()));
}

export const FACTS_BLOCK: WorkBlockKind = {
  component: FactsBlock,
  has: (item, _type, entry) => factsOf(item, entry).length > 0,
  headed: false,
};
