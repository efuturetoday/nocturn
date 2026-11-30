import type { Type } from '@angular/core';
import { ActionControl, DrillControl } from './key-control';
import { PickerControl } from './picker-control';
import type { BlockControlRenderer } from './renderer';
import { SegmentControl } from './segment-control';

/** What the shell does with a control's answer: show a detail (a block of its own, in a sheet), say
    an answer in one line, or nothing (a choice's new frame arrives as the block's next update). */
export type ControlAnswerUse = 'detail' | 'say' | 'none';

/** A kind of control on a live block, as the app draws it. */
export interface BlockControlKind {
  renderer: Type<BlockControlRenderer>;
  answer: ControlAnswerUse;
  /** A tap on the block's drawing uses it (the first such control). */
  opensOnTap?: boolean;
}

/**
 * Every control a live block can carry, by its kind (internal/widget's registry names, ADR-38). The
 * views are block kinds (`BLOCK_KINDS`, shared/blocks); controls are a registry of their own because
 * they are not drawn alone but in a live block's row, which `app-block` lays out. The one place a
 * control kind is named: a new kind is a renderer and a line here; a kind not listed is left out of
 * the row.
 */
export const BLOCK_CONTROLS: Readonly<Record<string, BlockControlKind>> = {
  segment: { renderer: SegmentControl, answer: 'none' },
  picker: { renderer: PickerControl, answer: 'none' },
  drill: { renderer: DrillControl, answer: 'detail', opensOnTap: true },
  action: { renderer: ActionControl, answer: 'say' },
};
