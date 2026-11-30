import type { InputSignal, InputSignalWithTransform } from '@angular/core';
import type { WidgetSize } from '../../core/protocol/nocturn-protocol';

/** One way a block can be saved or copied, as the Save sheet offers it. */
export interface SaveOption {
  text: string;
  handler: () => void;
}

/**
 * What a block's renderer is: a component that takes the block's data through four narrow inputs and
 * nothing else (no chat service, no transcript, no widget service), draws it, says itself when it
 * cannot, and offers what it can be saved as. `app-block` mounts one by the block's kind
 * (registry.ts), in every place: a chat's box, a bare drawing, a cell of Home's front panel.
 *
 * The data is always the body as text, the one form a block has on the wire, in the transcript and in
 * its source view. A kind whose body is JSON (`json` in its registry line) reads it itself
 * (`readModel`); a live block's frame reaches it the same way, its model written as JSON (`live.ts`).
 */
export interface BlockRenderer {
  /** The block's body, in the form its kind names. */
  readonly body: InputSignal<string>;
  /** Kind and title, for a screen reader and file names. */
  readonly label: InputSignal<string>;
  /** Drawn on the whole screen. */
  readonly full: InputSignalWithTransform<boolean, unknown>;
  /** Drawn in a cell of a panel, at this size (`small`, `wide`, `tall`; one of its kind's `sizes`):
      a smaller figure, fewer rows, and for `tall` more rows or more height. Null where it is not in a
      cell (a chat's box, the whole screen). A kind that draws alike every way takes it and ignores
      it. */
  readonly compact: InputSignal<WidgetSize | null>;
  /** What this block can be saved as, beyond copying its source (the shell adds that). */
  saveOptions(): SaveOption[];
}
