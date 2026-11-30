import { InjectionToken, type Signal } from '@angular/core';

/**
 * What a page with a composer lets a block do with it: put the start of a message there, for the
 * person to finish. A chat page provides it; where nothing does (a read-only run, a work item's
 * chat), a block offers no "Ask to change…".
 */
export interface BlockAsk {
  /** Whether a message can be written now. */
  readonly canAsk: Signal<boolean>;
  /** Put `text` in the composer, after what is written, and the caret after it. */
  ask(text: string): void;
}

export const BLOCK_ASK = new InjectionToken<BlockAsk>('BLOCK_ASK');

/** The words a change starts with: the block by its title, else by its kind. */
export function askToChange(name: string): string {
  return `Change ${name}: `;
}
