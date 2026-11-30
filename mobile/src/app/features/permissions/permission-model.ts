/**
 * The permission tree as the pages read it: who a holder is, what a node is called, what a cell
 * looks like and where it came from in words, and the tree cut into the rows of one holder's column.
 * Plain functions over the wire types (`view.PermissionTree`), tested without a page.
 */

import type {
  Cell,
  Chat,
  Device,
  HolderKind,
  PermissionCell,
  PermissionHolder,
  PermissionNode,
  PermissionTree,
} from '../../core/protocol/nocturn-protocol';
import type { CellVariant, Signal } from '../../shared/ui';
import {
  HOLDER_GROUPS,
  type HolderGroup,
  type HolderGroupId,
  holderRank,
  kindSpec,
} from '../../core/holders/holder-kinds';
import type { TargetTypeName } from './pattern-input';

/** How long "for a while" lasts when it is given (`forAWhile`, default 2 h): a timed grant's track
    measures its time left against this, because a tick carries when it ends and not when it began. */
export const FOR_A_WHILE_MS = 2 * 60 * 60_000;

// ── holders ───────────────────────────────────────────────────────────────────

/** A holder as the pages show it: its kind from the tree, its words from the register. */
export interface HolderView {
  id: string;
  kind: HolderKind;
  group: HolderGroupId;
  /** What it is called: Chat, Voice, an agent's or extension's name, a device's name. */
  label: string;
  /** The label is an identifier, set as written. */
  ident: boolean;
  /** The word under its name in a column head or a tab: agent, device, widget, by itself. */
  cap: string;
  /** The kind before where a cell comes from: "Agent · set by you". */
  kindLabel: string;
}

export function holderView(h: PermissionHolder, devices: readonly Device[] = []): HolderView {
  const spec = kindSpec(h.kind);
  return {
    id: h.id,
    kind: spec.kind,
    group: spec.group,
    label: spec.name(h.id, { devices }),
    ident: spec.ident,
    cap: spec.cap,
    kindLabel: spec.label,
  };
}

/** The tree's holders in the order every list shows them: by group (Built in, Agents, Widgets &
    watches, Devices, Extensions), then kind, then name. */
export function holdersOf(tree: PermissionTree | null, devices: readonly Device[] = []): HolderView[] {
  return (tree?.holders ?? [])
    .map((h) => ({ view: holderView(h, devices), rank: holderRank(h.kind) }))
    .sort((a, b) => a.rank[0] - b.rank[0] || a.rank[1] - b.rank[1] || a.view.label.localeCompare(b.view.label))
    .map((x) => x.view);
}

/** The holders cut into their groups, in the groups' order; a group with nobody is left out. */
export function groupsOf(holders: readonly HolderView[]): { group: HolderGroup; holders: HolderView[] }[] {
  return HOLDER_GROUPS.map((group) => ({ group, holders: holders.filter((h) => h.group === group.id) })).filter(
    (g) => g.holders.length,
  );
}

/** "2 agents", "1 device". */
export function countOf(group: HolderGroup, n: number): string {
  return `${n} ${n === 1 ? group.one : group.many}`;
}

/** The name after the holder's prefix: the agent's, the device's id, the extension's. */
export function holderName(holder: string): string {
  const i = holder.indexOf(':');
  return i < 0 ? holder : holder.slice(i + 1);
}

// ── nodes and targets ─────────────────────────────────────────────────────────

/** How a target type is spoken of. */
export interface TypeWords {
  by: string;
  plural: string;
  any: string;
  other: string;
  one: string;
}

const TYPE_WORDS: Record<TargetTypeName, TypeWords> = {
  host: { by: 'by host', plural: 'Hosts', any: 'Any host', other: 'Other hosts', one: 'host' },
  path: { by: 'by path', plural: 'Paths', any: 'Any path', other: 'Other paths', one: 'path' },
  address: { by: 'by recipient', plural: 'Recipients', any: 'Anyone', other: 'Anyone else', one: 'recipient' },
  glob: { by: 'by pattern', plural: 'Patterns', any: 'Anything', other: 'Anything else', one: 'pattern' },
  ssh: {
    by: 'by host and command',
    plural: 'Commands',
    any: 'Any command anywhere',
    other: 'Other commands',
    one: 'command',
  },
};

export function typeWords(type?: string): TypeWords {
  return TYPE_WORDS[(type ?? '') as TargetTypeName] ?? TYPE_WORDS.glob;
}

/** The explicit pattern that allows every target: a blank cheque wherever it is allowed. */
export const ANY = '*';

/** What a target pattern is called: `*` is "Any host", "" (the tool itself) "Other hosts". */
export function patternLabel(pattern: string, type?: string): string {
  if (pattern === ANY) return typeWords(type).any;
  if (pattern === '') return typeWords(type).other;
  return pattern;
}

/** The route to a node's page: the node's path as one segment, a target pattern as `?target=`.
    `/app/permissions/node/mcp%2Fportainer`, `/app/permissions/node/builtin%2Fhttp_read?target=github.com`. */
export function nodeLink(id: string, target?: string): { commands: string[]; queryParams?: { target: string } } {
  return { commands: ['/app/permissions/node', id], ...(target ? { queryParams: { target } } : {}) };
}

/** A node and the nodes above it, found by id; a target row has its tool's id, so tools win. */
export function findNode(
  tree: PermissionTree | null,
  id: string,
): { node: PermissionNode; ancestors: PermissionNode[] } | null {
  if (!tree) return null;
  const walk = (nodes: readonly PermissionNode[], above: PermissionNode[]): ReturnType<typeof findNode> => {
    for (const n of nodes) {
      if (n.kind === 'target') continue;
      if (n.id === id) return { node: n, ancestors: above };
      const found = walk(n.children ?? [], [...above, n]);
      if (found) return found;
    }
    return null;
  };
  return walk(tree.nodes, []);
}

export function patternsOf(node: PermissionNode): PermissionNode[] {
  return (node.children ?? []).filter((c) => c.kind === 'target');
}

export function cellOf(node: PermissionNode, holder: string): PermissionCell | undefined {
  return node.cells.find((c) => c.holder === holder);
}

/**
 * The cells at a pattern no rule names yet (Any host before anyone set it, a pattern being added):
 * what the tool's own cell gives a target it does not list. Allow is not inherited, so it is Ask.
 */
export function cellsBelow(tool: PermissionNode): PermissionCell[] {
  return tool.cells.map((c) => {
    const inherited = c.origin === 'set' || c.origin === 'timed' || c.origin === 'inherited';
    return {
      holder: c.holder,
      cell: c.cell === 'allow' ? 'ask' : c.cell,
      origin: inherited ? 'inherited' : c.origin,
      ...(inherited ? { node: c.origin === 'inherited' ? c.node : tool.id } : {}),
      ...(c.origin === 'inherited' && c.target ? { target: c.target } : {}),
      ...(c.source ? { source: c.source } : {}),
      ...(c.beyond ? { beyond: true } : {}),
      where: c.where,
    };
  });
}

// ── cells ─────────────────────────────────────────────────────────────────────

/** How a cell is drawn: its LED and word, set or default or timed or locked, and the time left. */
export interface CellLook {
  state: Signal;
  word: string;
  variant: CellVariant;
  detail?: string;
}

/** The time left, short: `1h`, `48m`, `now`. */
export function left(until: string, now: number): string {
  const ms = Date.parse(until) - now;
  if (ms <= 60_000) return 'now';
  const min = Math.floor(ms / 60_000);
  return min >= 60 ? `${Math.floor(min / 60)}h` : `${min}m`;
}

/** The time left, long: `1 h 08 left`, `48 min left`. */
export function leftLong(until: string, now: number): string {
  const min = Math.max(0, Math.floor((Date.parse(until) - now) / 60_000));
  if (min >= 60) return `${Math.floor(min / 60)} h ${String(min % 60).padStart(2, '0')} left`;
  return `${min} min left`;
}

/** HH:MM in local time. */
export function clockOf(at: string): string {
  const d = new Date(at);
  return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
}

/**
 * A cell as its column shows it. A chat's timed grant at the place shows as a timed Allow with the
 * time left (the Chat column is every chat, and one of them may do it now); a lock shows before
 * Chat's LED; a cell nobody set here is hollow.
 */
export function lookOf(c: PermissionCell, locked: boolean, now: number): CellLook {
  const tick = c.ticks?.[0];
  if (tick) return { state: 'allow', word: 'allow', variant: 'timed', detail: left(tick.until, now) };
  if (c.origin === 'timed' && c.until)
    return { state: 'allow', word: 'allow', variant: 'timed', detail: left(c.until, now) };
  // A lock keeps answers from allowing, and only a chat's answers are ever remembered: it is drawn
  // in the Chat column, where it changes what an answer can do.
  if (locked && c.holder === 'chat') return { state: c.cell, word: c.cell, variant: 'locked' };
  return { state: c.cell, word: c.cell, variant: c.origin === 'set' ? 'set' : 'default' };
}

/** A row's cell for a holder as a column draws it, or the cell the owner just chose (`pending`) while
    the tree catches up. */
export function lookFor(r: TreeRow, holder: string, now: number, pending: Cell | null): CellLook {
  if (pending) return { state: pending, word: pending, variant: 'set' };
  if (r.cell.holder === holder) return r.look;
  const cell = rowCellOf(r, holder);
  return cell ? lookOf(cell, r.locked, now) : r.look;
}

/** What a chat is called, or a short form of its id. */
export function chatName(id: string, chats: readonly Chat[]): string {
  return chats.find((c) => c.id === id)?.name ?? `chat ${id.slice(0, 6)}`;
}

/** Where a cell's value came from, in words: "Set by you", "Set by your answer in “Install Immich”". */
export function whereWords(c: PermissionCell, chats: readonly Chat[] = []): string {
  switch (c.origin) {
    case 'set':
      return sourceWords(c.source, chats);
    case 'timed':
      return c.until ? `Timed until ${clockOf(c.until)}` : 'Timed';
    case 'inherited': {
      const from = c.node ? (c.target ? `${patternLabel(c.target)} of ${lastOf(c.node)}` : lastOf(c.node)) : 'above';
      return `Inherited from ${from}`;
    }
    case 'default':
      return 'Default';
    default:
      return 'Nothing by default';
  }
}

function sourceWords(source: string | undefined, chats: readonly Chat[]): string {
  if (!source || source === 'owner') return 'Set by you';
  const answer = /^answer in chat (.+)$/.exec(source);
  if (answer) return `Set by your answer in “${chatName(answer[1], chats)}”`;
  const installed = /^installed with (.+)$/.exec(source);
  if (installed) return `Installed with ${installed[1]}`;
  return `Set: ${source}`;
}

function lastOf(id: string): string {
  return id.slice(id.lastIndexOf('/') + 1);
}

/** Lower-case the first letter, for a where after a kind ("Agent · set by you"). */
export function lower(s: string): string {
  return s ? s[0].toLowerCase() + s.slice(1) : s;
}

/**
 * Which cells cannot be chosen at a place, and why, for the owner's edit:
 * - Allow on a tool that takes targets covers no target: allow a pattern, or Any host;
 * - Allow on a group is not inherited by its tools;
 * - a secret with no destination cannot be sent anywhere;
 * - a place locked to ask holds Ask or Off (Chat's lock rule would be replaced by the Allow).
 */
export function allowBlocked(
  node: PermissionNode,
  pattern: string | null,
  holder: string,
  lockedHere: boolean,
): string | null {
  if (node.kind === 'group') return `Allow is not inherited: allow a tool of ${node.name}, not the whole ${node.name}.`;
  if (node.kind === 'secret' && !node.destinations?.length) {
    return 'This secret has no destination: set one in Vaultwarden before it can be used.';
  }
  if (node.kind === 'tool' && node.type && !pattern) {
    const w = typeWords(node.type);
    return `Allow on ${node.name} itself covers no ${w.one}. Allow a ${w.one} instead, or ${w.any}.`;
  }
  if (lockedHere && holder === 'chat') return 'Always ask is on here: turn it off before allowing.';
  return null;
}

// ── one holder's column, as rows ──────────────────────────────────────────────

export type Filter = 'all' | 'changed' | 'timed' | 'allowed';

/** One row of a holder's column: a tool, a target pattern under one, or a secret. */
export interface TreeRow {
  key: string;
  /** The node the row edits: the tool for a target row. */
  node: PermissionNode;
  /** The target pattern, for a target row. */
  pattern: string | null;
  name: string;
  sub: string;
  /** A sub-line in amber: a blank cheque, a secret with nowhere to go. */
  warn?: string;
  guide: 'mid' | 'last' | null;
  cell: PermissionCell;
  locked: boolean;
  look: CellLook;
}

export interface TreeSection {
  key: string;
  label: string;
  /** The identifier the section is about (a server's or a plugin's name), after the label. */
  ident?: string;
  count?: string;
  /** The group the section is (an MCP server, a plugin): its page holds the server's own cells. */
  group?: PermissionNode;
  rows: TreeRow[];
}

interface ColumnOptions {
  filter: Filter;
  query: string;
  showAll: boolean;
  now: number;
  /** What a chat is called, for a timed grant's sub-line. */
  chat: (id: string) => string;
  /** The matrix: a row passes the filter when any of these holders' cells there does. */
  across?: readonly string[];
}

export interface Column {
  sections: TreeSection[];
  counts: Record<Cell, number>;
  /** Places this holder has nothing at, left out unless asked for. */
  hidden: number;
}

function rowFor(
  node: PermissionNode,
  tool: PermissionNode | null,
  holder: string,
  guide: TreeRow['guide'],
  now: number,
  chat: (id: string) => string,
): TreeRow | null {
  const cell = cellOf(node, holder);
  // A place the holder cannot reach (an extension's code outside what it uses) is not its row.
  if (!cell || cell.beyond) return null;
  const locked = !!node.locked;
  const look = lookOf(cell, locked, now);
  if (node.kind === 'target' && tool) {
    const any = node.pattern === ANY;
    const tick = cell.ticks?.[0];
    return {
      key: `${tool.id}|${node.pattern}`,
      node: tool,
      pattern: node.pattern ?? '',
      name: patternLabel(node.pattern ?? '', tool.type),
      sub: tick ? `until ${clockOf(tick.until)} · chat ${chat(tick.chat)}` : any ? ANY : '',
      warn: any && look.state === 'allow' ? 'blank cheque' : undefined,
      guide,
      cell,
      locked,
      look,
    };
  }
  const patterns = patternsOf(node);
  let sub = '';
  let warn: string | undefined;
  if (node.kind === 'secret') {
    if (node.destinations?.length) sub = `only to ${node.destinations.join(', ')}`;
    else warn = 'no destination · cannot be used';
  } else if (node.type) {
    sub =
      typeWords(node.type).by +
      (patterns.length ? ` · ${patterns.length} ${patterns.length === 1 ? 'rule' : 'rules'}` : '');
  } else if (!node.id.startsWith('builtin/') && look.state === 'allow') {
    warn = 'no target named · blank cheque';
  }
  const tick = cell.ticks?.[0];
  if (tick) sub = `until ${clockOf(tick.until)} · chat ${chat(tick.chat)}`;
  return { key: node.id, node, pattern: null, name: node.name, sub, warn, guide, cell, locked, look };
}

function cellPasses(cell: PermissionCell, look: CellLook, filter: Filter): boolean {
  switch (filter) {
    case 'changed':
      return cell.origin === 'set' || cell.origin === 'timed' || !!cell.ticks?.length;
    case 'timed':
      return look.variant === 'timed';
    case 'allowed':
      return look.state === 'allow';
    default:
      return true;
  }
}

/** The cell of a row (a tool, or a pattern under one) for any holder. */
export function rowCellOf(r: Pick<TreeRow, 'node' | 'pattern'>, holder: string): PermissionCell | undefined {
  const place =
    r.pattern === null ? r.node : r.node.children?.find((c) => c.kind === 'target' && c.pattern === r.pattern);
  return place ? cellOf(place, holder) : undefined;
}

function passes(r: TreeRow, o: ColumnOptions): boolean {
  if (!o.across) return cellPasses(r.cell, r.look, o.filter);
  return o.across.some((h) => {
    const c = rowCellOf(r, h);
    return !!c && !c.beyond && cellPasses(c, lookOf(c, r.locked, o.now), o.filter);
  });
}

function matches(r: TreeRow, query: string): boolean {
  if (!query) return true;
  const q = query.toLowerCase();
  return [r.name, r.node.id, r.pattern ?? '', ...(r.node.destinations ?? [])].some((s) => s.toLowerCase().includes(q));
}

/** A tool and its target rows, cut by the filter: a tool stays when it or one of its targets passes. */
function toolRows(
  tool: PermissionNode,
  holder: string,
  nested: boolean,
  last: boolean,
  opts: ColumnOptions,
  hidden: { n: number },
): TreeRow[] {
  const head = rowFor(tool, null, holder, nested ? (last ? 'last' : 'mid') : null, opts.now, opts.chat);
  if (!head) return [];
  const targets = patternsOf(tool)
    .map((t) => rowFor(t, tool, holder, null, opts.now, opts.chat))
    .filter((r): r is TreeRow => r !== null);
  const visible = (r: TreeRow): boolean => opts.showAll || r.cell.origin !== 'none' || opts.filter !== 'all';
  for (const r of [head, ...targets]) if (!visible(r)) hidden.n++;
  const kept = targets.filter((r) => visible(r) && passes(r, opts) && matches(r, opts.query));
  const headPasses = visible(head) && passes(head, opts) && matches(head, opts.query);
  if (!headPasses && !kept.length) return [];
  kept.forEach((r, i) => (r.guide = i === kept.length - 1 ? 'last' : 'mid'));
  return [head, ...kept];
}

/** Every place a column counts: tools, target patterns and secrets, not groups. */
export function places(nodes: readonly PermissionNode[]): PermissionNode[] {
  const out: PermissionNode[] = [];
  for (const n of nodes) {
    if (n.kind !== 'group') out.push(n);
    out.push(...places(n.children ?? []));
  }
  return out;
}

/**
 * One holder's column as sections: Built-in tools, one per MCP server, one per plugin, Secrets. A
 * holder that has nothing at a place (an agent, a remote device: they start with nothing) does not
 * list it unless `showAll`; `hidden` says how many were left out.
 */
export function columnOf(tree: PermissionTree, holder: string, opts: Partial<ColumnOptions> & { now: number }): Column {
  const o: ColumnOptions = {
    filter: opts.filter ?? 'all',
    query: opts.query?.trim() ?? '',
    showAll: opts.showAll ?? false,
    now: opts.now,
    chat: opts.chat ?? ((id) => `chat ${id.slice(0, 6)}`),
    across: opts.across,
  };
  const hidden = { n: 0 };
  const sections: TreeSection[] = [];
  const counts: Record<Cell, number> = { allow: 0, ask: 0, off: 0 };
  for (const n of places(tree.nodes)) {
    const c = cellOf(n, holder);
    if (c && !c.beyond) counts[c.ticks?.length ? 'allow' : c.cell]++;
  }

  for (const top of tree.nodes) {
    const kids = top.children ?? [];
    if (top.id === 'mcp' || top.id === 'plugin') {
      for (const g of kids.filter((k) => k.kind === 'group')) {
        const tools = (g.children ?? []).filter((k) => k.kind !== 'group');
        const rows = tools.flatMap((t, i) => toolRows(t, holder, true, i === tools.length - 1, o, hidden));
        sections.push({
          key: g.id,
          label: top.id === 'mcp' ? 'MCP' : 'Plugin',
          ident: g.name,
          group: g,
          count: `${tools.length} ${tools.length === 1 ? 'tool' : 'tools'}`,
          rows,
        });
      }
      continue;
    }
    const label = { builtin: 'Built-in tools', secret: 'Secrets' }[top.id] ?? top.name;
    const leaves = kids.filter((k) => k.kind !== 'group');
    sections.push({ key: top.id, label, rows: leaves.flatMap((t) => toolRows(t, holder, false, false, o, hidden)) });
  }
  return { sections: sections.filter((s) => s.rows.length), counts, hidden: hidden.n };
}

/** The one sentence that sums a column: "Chat may do 9 things without asking, asks for 6, and 3 are off." */
export function summary(label: string, counts: Record<Cell, number>): string {
  return `${label} may do ${counts.allow} ${counts.allow === 1 ? 'thing' : 'things'} without asking, asks for ${counts.ask}, and ${counts.off} ${counts.off === 1 ? 'is' : 'are'} off.`;
}
