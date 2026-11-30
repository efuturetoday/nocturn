import type { InputSignal, InputSignalWithTransform } from '@angular/core';

/** Use the control with the input its kind takes ({value} for a choice, nothing for a key). */
export type UseControl = (input?: Record<string, unknown>) => void;

/**
 * What a live block's control renderer is: a component handed the control's model, whether it can be
 * used now, and how to use it. The shell that mounts it (`app-block`'s controls row) sends the use
 * through the place that shows the block and handles the answer the way the kind's registry entry
 * says (`answer`). A model comes from the daemon, so a renderer draws text as text, never as markup.
 */
export interface BlockControlRenderer {
  readonly model: InputSignal<unknown>;
  readonly disabled: InputSignalWithTransform<boolean, unknown>;
  readonly use: InputSignal<UseControl>;
}
