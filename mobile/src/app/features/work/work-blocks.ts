import { ChangeDetectionStrategy, Component, computed, input, isDevMode, output } from '@angular/core';
import { NgComponentOutlet } from '@angular/common';
import type { WorkBlock, WorkItem, WorkType } from '../../core/protocol/nocturn-protocol';
import { NSectionHead } from '../../shared/ui';
import type { CallEdit } from './blocks/call-editor';
import { WORK_BLOCKS } from './blocks/registry';
import type { WorkBlockEmit, WorkBlockKind } from './blocks/work-block';

/** A tick of a checklist entry: which block, which entry, ticked or not. */
export interface Tick {
  block: number;
  index: number;
  done: boolean;
}

/** One entry of the layout as drawn: its kind (null for a name the app has no block for), its index in
    the layout (what an action names) and what its component is handed. */
interface Drawn {
  i: number;
  entry: WorkBlock;
  kind: WorkBlockKind | null;
  inputs: Record<string, unknown>;
}

/** What a type the app was not told of yet shows: its body and its files. */
const UNTYPED: WorkBlock[] = [{ block: 'markdown' }, { block: 'attachments' }];

/**
 * An item drawn from its type's layout: each entry in order, by the component its kind has in
 * `WORK_BLOCKS` (blocks/registry.ts), under the entry's label where the kind takes one. An entry with
 * nothing to show draws nothing; a kind the app does not know draws nothing either (in a development
 * build, one quiet line naming it). This shell knows no kind and no type: a type is its layout, a
 * block is a component.
 *
 * What a block does reaches the page as this shell's outputs, each with the block's place in the
 * layout: a tick, an action, an edit of the draft's call (only while `editable`).
 */
@Component({
  selector: 'app-work-blocks',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NgComponentOutlet, NSectionHead],
  template: `
    @for (b of blocks(); track b.i) {
      @if (b.kind; as k) {
        @if (k.headed && b.entry.label) {
          <n-section-head [label]="b.entry.label" />
        }
        <ng-container *ngComponentOutlet="k.component; inputs: b.inputs" />
      } @else {
        <p class="unknown">No block “{{ b.entry.block }}” in this app</p>
      }
    }
  `,
  styleUrl: './work-blocks.scss',
})
export class WorkBlocks {
  readonly item = input.required<WorkItem>();
  readonly type = input<WorkType>();
  readonly ws = input.required<string>();
  /** The draft's call may be changed: it waits for an answer. */
  readonly editable = input(false);

  readonly tick = output<Tick>();
  readonly act = output<number>();
  readonly callEdit = output<CallEdit>();

  private readonly dev = isDevMode();

  /** The layout's entries that have something to show (or, in development, that the app cannot
      draw). */
  protected readonly blocks = computed((): Drawn[] => {
    const item = this.item();
    const type = this.type();
    const ws = this.ws();
    const layout = type?.layout ?? UNTYPED;
    return layout.flatMap((entry, i): Drawn[] => {
      const kind = Object.hasOwn(WORK_BLOCKS, entry.block) ? WORK_BLOCKS[entry.block] : null;
      if (!kind) return this.dev ? [{ i, entry, kind: null, inputs: {} }] : [];
      if (!kind.has(item, type, entry)) return [];
      return [{ i, entry, kind, inputs: { item, type, entry, ws, emit: this.emitFor(i) } }];
    });
  });

  /** What the block at index i of the layout tells the page, as this shell's outputs. */
  private emitFor(i: number): WorkBlockEmit {
    const emit: WorkBlockEmit = {
      tick: (index, done) => this.tick.emit({ block: i, index, done }),
      act: () => this.act.emit(i),
    };
    return this.editable() ? { ...emit, callEdit: (e) => this.callEdit.emit(e) } : emit;
  }
}
