import { ChangeDetectionStrategy, Component, computed } from '@angular/core';
import { NButton } from '../../../shared/ui';
import { lookup, type Data } from './data';
import { WorkBlockBase, type WorkBlockKind } from './work-block';

/** One entry of a checklist block. */
export interface Entry {
  text: string;
  done: boolean;
}

/** The entries at a checklist block's path; an entry that is a bare string counts, unticked. */
export function checklistOf(data: unknown, path: string | undefined): Entry[] {
  const v = lookup(data, path);
  if (!Array.isArray(v)) return [];
  return v.flatMap((e): Entry[] => {
    if (typeof e === 'string') return [{ text: e, done: false }];
    if (e && typeof e === 'object' && typeof (e as Data)['text'] === 'string') {
      return [{ text: (e as Data)['text'] as string, done: (e as Data)['done'] === true }];
    }
    return [];
  });
}

/** Data with entry `index` of the checklist at `path` ticked or not; nothing else changes. */
export function withChecked(data: unknown, path: string | undefined, index: number, done: boolean): Data {
  const root: Data = structuredClone((data as Data) ?? {});
  const parts = (path ?? '').replace(/^\//, '').split('/').filter(Boolean);
  let parent: unknown = root;
  for (const p of parts.slice(0, -1)) parent = Array.isArray(parent) ? parent[Number(p)] : (parent as Data)?.[p];
  const key = parts[parts.length - 1];
  const list = key === undefined ? null : Array.isArray(parent) ? parent[Number(key)] : (parent as Data)?.[key];
  if (!Array.isArray(list) || index < 0 || index >= list.length) return root;
  const e = list[index];
  list[index] = typeof e === 'string' ? { text: e, done } : { ...(e as Data), done };
  return root;
}

/** `checklist`: the entries at its path to tick, each a whole row, then its actions with the count
    ticked ("Add ticked to shopping list · 2"). */
@Component({
  selector: 'app-work-checklist-block',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NButton],
  template: `
    <ul class="check" role="list">
      @for (e of entries(); track $index; let j = $index) {
        <li>
          <button
            type="button"
            role="checkbox"
            [attr.aria-checked]="e.done"
            [class.done]="e.done"
            (click)="emit().tick(j, !e.done)"
          >
            <span class="box" aria-hidden="true"></span>
            <span class="text">{{ e.text }}</span>
          </button>
        </li>
      }
    </ul>
    @for (a of entry().actions ?? []; track a.label) {
      <button n-button small block type="button" class="act" [disabled]="!ticked()" (click)="emit().act()">
        {{ a.label }}{{ ticked() ? ' · ' + ticked() : '' }}
      </button>
    }
  `,
  styleUrl: './checklist-block.scss',
})
export class ChecklistBlock extends WorkBlockBase {
  protected readonly entries = computed(() => checklistOf(this.item().data, this.entry().path));
  protected readonly ticked = computed(() => this.entries().filter((e) => e.done).length);
}

export const CHECKLIST_BLOCK: WorkBlockKind = {
  component: ChecklistBlock,
  has: (item, _type, entry) => checklistOf(item.data, entry.path).length > 0,
  headed: true,
};
