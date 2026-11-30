/**
 * The holder kinds (a column of the permission tree each holder is), as data: what a holder of each
 * kind is called, the group it is folded into, the word under its name. The daemon sends each
 * holder's kind (`view.PermissionHolder`, from `permtree`'s register); the app never reads a kind
 * off the holder's string, except where it plays the daemon (the demo) and must say what the daemon
 * would (`holderKindOf`). Every page that shows holders reads them from here: the matrix's groups
 * and column heads, the phone's tabs and its sheet of other holders, the node page's segments.
 *
 * A kind the daemon adds after this build is shown under its own id in "Other holders", never as a
 * chat (`kindSpec`).
 */

import type { Device, HolderKind } from '../protocol/nocturn-protocol';

/** The groups the holders are shown in, in this order. */
export type HolderGroupId = 'builtin' | 'agents' | 'standing' | 'devices' | 'extensions' | 'other';

export interface HolderGroup {
  id: HolderGroupId;
  /** The group's name: the matrix's column head, the sheet's section head, the node page's segment. */
  label: string;
  /** The segment's word where five must share a phone's width ("Widgets"). */
  short: string;
  /** One holder of the group in a count ("2 agents"), singular and plural. */
  one: string;
  many: string;
  /** What the holders of the group are, said once where the group is shown. */
  about: string;
  /** The owner's own surfaces: always their own columns and tabs, never folded. */
  fixed?: boolean;
}

export const HOLDER_GROUPS: readonly HolderGroup[] = [
  {
    id: 'builtin',
    label: 'Built in',
    short: 'Built in',
    one: 'surface',
    many: 'surfaces',
    about: 'You: every chat, and what you say aloud.',
    fixed: true,
  },
  {
    id: 'agents',
    label: 'Agents',
    short: 'Agents',
    one: 'agent',
    many: 'agents',
    about: 'Agents run on their own, on a schedule or when fired, and ask you out of band.',
  },
  {
    id: 'standing',
    label: 'Widgets & watches',
    short: 'Widgets',
    one: 'widget or watch',
    many: 'widgets and watches',
    about: 'A widget or a watch refreshes on its own and calls only what accepting it allowed.',
  },
  {
    id: 'devices',
    label: 'Devices',
    short: 'Devices',
    one: 'device',
    many: 'devices',
    about: 'Paired devices that call tools as a remote agent, such as an MCP client.',
  },
  {
    id: 'extensions',
    label: 'Extensions',
    short: 'Extensions',
    one: 'extension',
    many: 'extensions',
    about:
      'What an extension’s code does by itself, not on the model’s behalf: only the tools its manifest declares, its own credentials and the profile fields it reads.',
  },
  {
    id: 'other',
    label: 'Other holders',
    short: 'Others',
    one: 'holder',
    many: 'holders',
    about: 'Holders this version of the app does not know yet.',
  },
];

const GROUPS: ReadonlyMap<HolderGroupId, HolderGroup> = new Map(HOLDER_GROUPS.map((g) => [g.id, g]));

export function holderGroup(id: HolderGroupId): HolderGroup {
  return GROUPS.get(id) as HolderGroup;
}

/** What the words of a holder may draw on. */
export interface HolderContext {
  devices: readonly Device[];
}

export interface HolderKindSpec {
  kind: HolderKind;
  /** The holder without a name (`chat`, `voice`); a named one starts with `prefix` (`agent:`). */
  bare?: string;
  prefix?: string;
  /** One holder of the kind, before where its cell comes from: "Agent · set by you". */
  label: string;
  /** The second line under its name, in a column head or a tab. */
  cap: string;
  group: HolderGroupId;
  /** Its name is an identifier (an agent's, a device's, an extension's): set as written. */
  ident: boolean;
  /** It can call only what its own column names (permtree's `caged`): elsewhere the tree marks its
      cells `beyond`. Read by the demo daemon, which computes that mark; the pages read the mark. */
  caged?: boolean;
  /** What to call one holder of the kind. */
  name(id: string, ctx: HolderContext): string;
}

const afterPrefix = (id: string): string => id.slice(id.indexOf(':') + 1);

/** The register, one entry per kind `permtree` knows (`holderKinds`, cell.go). */
export const HOLDER_KINDS: Readonly<Record<HolderKind, HolderKindSpec>> = {
  chat: {
    kind: 'chat',
    bare: 'chat',
    prefix: 'chat:',
    label: 'Chat',
    cap: 'every chat',
    group: 'builtin',
    ident: false,
    name: () => 'Chat',
  },
  voice: {
    kind: 'voice',
    bare: 'voice',
    label: 'Voice',
    cap: 'spoken',
    group: 'builtin',
    ident: false,
    name: () => 'Voice',
  },
  agent: {
    kind: 'agent',
    prefix: 'agent:',
    label: 'Agent',
    cap: 'agent',
    group: 'agents',
    ident: true,
    name: afterPrefix,
  },
  widget: {
    kind: 'widget',
    prefix: 'widget:',
    label: 'Widget',
    cap: 'widget',
    group: 'standing',
    ident: true,
    caged: true,
    name: afterPrefix,
  },
  watch: {
    kind: 'watch',
    prefix: 'watch:',
    label: 'Watch',
    cap: 'watch',
    group: 'standing',
    ident: true,
    caged: true,
    name: afterPrefix,
  },
  remote: {
    kind: 'remote',
    prefix: 'remote:',
    label: 'Device',
    cap: 'device',
    group: 'devices',
    ident: true,
    name: (id, ctx) => {
      const device = afterPrefix(id);
      return ctx.devices.find((d) => d.id === device)?.name ?? device;
    },
  },
  ext: {
    kind: 'ext',
    prefix: 'ext:',
    label: 'By itself',
    cap: 'by itself',
    group: 'extensions',
    ident: true,
    caged: true,
    name: afterPrefix,
  },
};

/** The order of the kinds within their groups (widgets before watches). */
const KIND_ORDER: readonly HolderKind[] = Object.keys(HOLDER_KINDS) as HolderKind[];

/** A kind's entry; one this build does not know is shown under its holder's own id, never as a chat. */
export function kindSpec(kind: string): HolderKindSpec {
  return (
    HOLDER_KINDS[kind as HolderKind] ?? {
      kind: kind as HolderKind,
      label: 'Holder',
      cap: kind || 'holder',
      group: 'other',
      ident: true,
      name: (id: string) => id,
    }
  );
}

/** The kind the daemon gives a holder, read from its form as `permtree.Holder.Kind` reads it: for the
    demo daemon, which plays the daemon. The pages take the kind the tree sends. */
export function holderKindOf(id: string): HolderKind | undefined {
  for (const k of KIND_ORDER) {
    const s = HOLDER_KINDS[k];
    if (s.bare === id) return k;
    if (s.prefix && id.startsWith(s.prefix) && id.length > s.prefix.length) return k;
  }
  return undefined;
}

/** The place of a holder in every list: by group, then kind, then name. */
export function holderRank(kind: string): [number, number] {
  const s = kindSpec(kind);
  const g = HOLDER_GROUPS.findIndex((x) => x.id === s.group);
  const k = KIND_ORDER.indexOf(kind as HolderKind);
  return [g, k < 0 ? KIND_ORDER.length : k];
}
