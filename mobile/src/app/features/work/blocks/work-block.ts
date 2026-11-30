import { Directive, input, type InputSignal, type Type } from '@angular/core';
import type { WorkBlock, WorkItem, WorkType } from '../../../core/protocol/nocturn-protocol';
import type { CallEdit } from './call-editor';

/**
 * What a block of an item's layout may tell the page it stands on. `app-work-blocks` binds each to the
 * block's place in the layout, so a block names only its own parts; where a block is only shown (an
 * earlier version) nothing listens.
 */
export interface WorkBlockEmit {
  /** Tick or untick entry `index` of the block's checklist. */
  tick(index: number, done: boolean): void;
  /** Run the block's action (a checklist's addTo). */
  act(): void;
  /** The draft's call as the owner edits it; absent where the call may not change (it was answered,
      or this is an earlier version), which is what keeps the editor read-only. */
  readonly callEdit?: (edit: CallEdit) => void;
}

/**
 * What a block's component is: one that takes these five inputs and nothing else (no work service, no
 * page), draws its entry of the layout from the item, and tells the page what the owner did through
 * `emit`. `app-work-blocks` mounts one by the entry's `block` (registry.ts).
 */
export interface WorkBlockView {
  /** The item drawn. */
  readonly item: InputSignal<WorkItem>;
  /** Its type, when the app was told of it (a block that reads the rest of the layout needs it). */
  readonly type: InputSignal<WorkType | undefined>;
  /** The block's entry in the layout: its path, label, facts, actions. */
  readonly entry: InputSignal<WorkBlock>;
  /** The workspace the item's attachments are in. */
  readonly ws: InputSignal<string>;
  readonly emit: InputSignal<WorkBlockEmit>;
}

/** What a block emits where nobody listens. */
const NOBODY: WorkBlockEmit = { tick: () => undefined, act: () => undefined };

/** The five inputs every block takes, declared once: a block's component extends it. */
@Directive()
export abstract class WorkBlockBase implements WorkBlockView {
  readonly item = input.required<WorkItem>();
  readonly type = input<WorkType | undefined>(undefined);
  readonly entry = input.required<WorkBlock>();
  readonly ws = input.required<string>();
  readonly emit = input<WorkBlockEmit>(NOBODY);
}

/** A kind of block, as the app draws it. */
export interface WorkBlockKind {
  /** The component that draws an entry of the kind. */
  readonly component: Type<WorkBlockView>;
  /** Whether the entry has anything to show for this item: one without draws nothing, nor its head. */
  has(item: WorkItem, type: WorkType | undefined, entry: WorkBlock): boolean;
  /** The entry's label stands over it as a section head; a facts block's facts carry their own. */
  readonly headed: boolean;
}
