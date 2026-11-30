/** The four signal colours. Colour means state and nothing else (a-spec.md, principle 4). */
export type Signal = 'allow' | 'ask' | 'off' | 'danger';

/** A permission cell's value: what the three-way switch chooses between. */
export type Cell = 'allow' | 'ask' | 'off';

/** How a state cell is drawn: set here, inherited (hollow), timed, or locked to always ask. */
export type CellVariant = 'set' | 'default' | 'timed' | 'locked';

/** One choice of a selector, a tab row or an option list. */
export interface Choice<T extends string = string> {
  value: T;
  label: string;
  /** The label is an identifier (an agent, a device, a host): set as written, never in capitals. */
  ident?: boolean;
  /** A second line: an option's explanation, a tab's holder kind. */
  sub?: string;
  /** Cannot be chosen. A selector hatches it, shows a lock and says why (`reason`). */
  locked?: boolean;
  reason?: string;
  /** Does something instead of being chosen ("+ Add"): a selector emits `picked` and keeps its value. */
  action?: boolean;
  /** A tab's count, part of its label ("WAITING 2"). */
  count?: number | string;
  /** Draw the count amber: something waits for the owner. */
  countAsk?: boolean;
  /** A tab whose value is chosen in a sheet: a chevron after its label (`n-tabs` `reselect`). */
  menu?: boolean;
}
