/**
 * The matrix from md up, folded by holder kind: Chat and Voice are columns of their own, then up to
 * three holders the owner compares (pinned), then one column per group of holders (Agents, Widgets &
 * watches, Devices, Extensions) whose cell sums the group. One group at a time is unfolded into its
 * holders' columns, which scroll sideways by themselves. Pure functions, tested without a page.
 */

import type { Cell, PermissionCell } from '../../core/protocol/nocturn-protocol';
import type { HolderGroup, HolderGroupId } from '../../core/holders/holder-kinds';
import { type CellLook, type HolderView, countOf, groupsOf } from './permission-model';

/** How many holders can be compared beside Chat at once. */
export const MAX_PINS = 3;

export interface GroupColumn {
  group: HolderGroup;
  holders: HolderView[];
}

/** The columns of the matrix, left to right: `lead`, the unfolded group's `open`, then `tail`. */
export interface MatrixLayout {
  /** Chat and Voice, then the pinned holders. */
  fixed: HolderView[];
  /** The folded groups before the unfolded one. */
  before: GroupColumn[];
  /** The unfolded group, its pinned holders left out (they stand among the fixed ones). */
  open: GroupColumn | null;
  after: GroupColumn[];
}

export function matrixLayout(
  holders: readonly HolderView[],
  expanded: HolderGroupId | null,
  pins: readonly string[],
): MatrixLayout {
  const pinned = pins.map((id) => holders.find((h) => h.id === id)).filter((h): h is HolderView => !!h);
  const groups = groupsOf(holders);
  const fixed = [...groups.filter((g) => g.group.fixed).flatMap((g) => g.holders), ...pinned];
  const folded = groups.filter((g) => !g.group.fixed);
  const at = folded.findIndex((g) => g.group.id === expanded);
  if (at < 0) return { fixed, before: folded, open: null, after: [] };
  const open = folded[at];
  return {
    fixed,
    before: folded.slice(0, at),
    open: { group: open.group, holders: open.holders.filter((h) => !pins.includes(h.id)) },
    after: folded.slice(at + 1),
  };
}

/** Pin or unpin a holder; a fourth is refused (the list comes back as it was). */
export function togglePin(pins: readonly string[], id: string): string[] {
  if (pins.includes(id)) return pins.filter((p) => p !== id);
  return pins.length >= MAX_PINS ? [...pins] : [...pins, id];
}

/** One holder's cell in a group, as the matrix found it. */
export interface MemberCell {
  holder: HolderView;
  cell: PermissionCell;
  look: CellLook;
}

/** A group's cell: its strongest state among the holders that reach the place, and how many hold it. */
export interface GroupSummary {
  /** null: no holder of the group reaches this place. */
  state: Cell | null;
  look: CellLook | null;
  allow: number;
  ask: number;
  off: number;
  /** The holders that allow or ask here, strongest first: what the group's sheet lists. */
  active: MemberCell[];
  /** For a screen reader: "Agents: 2 allow, 1 ask". */
  label: string;
}

const RANK: Record<Cell, number> = { allow: 0, ask: 1, off: 2 };

export function groupSummary(group: HolderGroup, cells: readonly MemberCell[]): GroupSummary {
  const reach = cells.filter((c) => !c.cell.beyond);
  const n = (s: Cell): number => reach.filter((c) => c.look.state === s).length;
  const allow = n('allow');
  const ask = n('ask');
  const off = n('off');
  const active = reach
    .filter((c) => c.look.state !== 'off')
    .sort(
      (a, b) => RANK[a.look.state as Cell] - RANK[b.look.state as Cell] || a.holder.label.localeCompare(b.holder.label),
    );
  if (!reach.length) {
    return { state: null, look: null, allow, ask, off, active, label: `${group.label}: none can reach this place` };
  }
  const state: Cell = allow ? 'allow' : ask ? 'ask' : 'off';
  const strongest = reach.filter((c) => c.look.state === state);
  const set = strongest.some((c) => c.look.variant !== 'default');
  const look: CellLook =
    state === 'off'
      ? { state, word: 'off', variant: 'default' }
      : { state, word: state, variant: set ? 'set' : 'default', detail: `· ${strongest.length}` };
  const parts = [allow && `${allow} allow`, ask && `${ask} ask`].filter(Boolean);
  const label = parts.length
    ? `${group.label}: ${parts.join(', ')}`
    : `${group.label}: ${reach.length === 1 ? 'the one' : `all ${reach.length}`} off`;
  return { state, look, allow, ask, off, active, label };
}

/** The head of a group's column: its name, and how many holders it folds ("6 holders"); `named` is
    the count in the group's own words ("6 agents") for what is read out. */
export function groupHead(g: GroupColumn): { label: string; count: string; named: string } {
  const n = g.holders.length;
  return { label: g.group.label, count: `${n} ${n === 1 ? 'holder' : 'holders'}`, named: countOf(g.group, n) };
}

/** Where the pins are kept on this device, per workspace. */
export function pinKey(ws: string): string {
  return `nocturn.permissions.compare.${ws}`;
}

/** The pins kept for a workspace, or none when storage cannot be read (a private window). */
export function loadPins(ws: string): string[] {
  try {
    const raw = globalThis.localStorage?.getItem(pinKey(ws));
    const list: unknown = raw ? JSON.parse(raw) : [];
    return Array.isArray(list) ? list.filter((x): x is string => typeof x === 'string').slice(0, MAX_PINS) : [];
  } catch {
    return [];
  }
}

export function savePins(ws: string, pins: readonly string[]): void {
  try {
    globalThis.localStorage?.setItem(pinKey(ws), JSON.stringify(pins));
  } catch {
    /* not kept: the pins hold until the page is left */
  }
}
