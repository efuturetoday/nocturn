import type {
  LibraryCatalog,
  LibraryEntry,
  MCPServer,
  PermissionTree,
  Plugin,
  Skill,
} from '../../core/protocol/nocturn-protocol';
import type { Signal } from '../../shared/ui';
import { columnOf, type TreeRow } from '../permissions/permission-model';

/** What an extension brings. An extension may bring several: a plugin with the skill that teaches its tools. */
export type Kind = 'mcp' | 'plugin' | 'skill';

/** The filter chips: everything, or one kind. */
export type KindFilter = 'all' | Kind;

const ORDER: Kind[] = ['mcp', 'plugin', 'skill'];

/** One installed extension: one folder of the tree, whatever it carries. */
export interface Installed {
  id: string;
  title: string;
  kinds: Kind[];
  server?: MCPServer;
  plugin?: Plugin;
  skill?: Skill;
  /** The catalog entry it came from, when the catalog has one by this id. */
  entry?: LibraryEntry;
}

/** The one thing a row needs from its owner, when it needs one. */
export type Need = 'sign-in' | 'retry' | 'credential';

/**
 * Where a server's sign-in can finish. `here`: this is the app, and the daemon signs in to the
 * server itself. `app-or-server`: this is a browser, which cannot receive the redirect the sign-in
 * returns on (the app's own `nocturn://` link; providers refuse a plain-http address that is not
 * loopback), so it is the phone app or `nocturn auth` on the server. `server`: the server is
 * declared with an OAuth client of its own, which only `nocturn auth` signs in with.
 */
export type SignInFrom = 'here' | 'app-or-server' | 'server';

/** Where a server's sign-in can finish, from how the app was loaded and the servers the daemon can
    sign in to itself (`auth.accounts`; null until it has answered). */
export function signInFrom(server: string, inApp: boolean, accounts: readonly string[] | null): SignInFrom {
  if (accounts && !accounts.includes(server)) return 'server';
  return inApp ? 'here' : 'app-or-server';
}

/** One thing left to do: the sentence, the key that does it here, and the daemon's own words, which
    the page folds away. */
export interface Todo {
  text: string;
  action?: Need;
  details?: string;
}

/** A row's state as an LED cell. */
export interface Cell {
  state: Signal;
  word: string;
}

/**
 * Skills, plugins and servers as one list.
 *
 * One folder is one extension, so a plugin and the skill that came in its folder are one row, and a
 * skill that names an extension it belongs to (`partOf`) is folded into it. Order: servers, plugins,
 * skills, each by name.
 */
export function mergeInstalled(
  skills: readonly Skill[],
  plugins: readonly Plugin[],
  servers: readonly MCPServer[],
  catalog: LibraryCatalog | null,
): Installed[] {
  const byId = new Map<string, Installed>();
  const entries = new Map((catalog?.entries ?? []).map((e) => [e.id, e]));
  const get = (id: string): Installed => {
    let item = byId.get(id);
    if (!item) {
      const entry = entries.get(id);
      item = { id, title: entry?.title ?? id, kinds: [], entry };
      byId.set(id, item);
    }
    return item;
  };
  for (const server of servers) Object.assign(get(server.name), { server });
  for (const plugin of plugins) Object.assign(get(plugin.name), { plugin });
  for (const skill of skills) {
    const home = [skill.partOf, skill.folder].find((id) => id && (byId.get(id)?.server || byId.get(id)?.plugin));
    const owner = home || skill.name;
    Object.assign(get(owner), { skill });
  }
  for (const item of byId.values()) {
    item.kinds = ORDER.filter((k) => (k === 'mcp' ? item.server : k === 'plugin' ? item.plugin : item.skill));
  }
  return [...byId.values()].sort(
    (a, b) => ORDER.indexOf(a.kinds[0]) - ORDER.indexOf(b.kinds[0]) || a.id.localeCompare(b.id),
  );
}

/**
 * What each kind of extension is, said once for every screen that names it (ADR-41: one line through
 * the nouns, `.agents/docs/model.md`'s Extension row). `label` is the card's and the product page's
 * cap word, `plural` the filter's, `short` the Installed row's kind column (40-odd px), `meaning` the
 * one line a newcomer reads. Each meaning is what the daemon does, not a hope:
 * - a skill's SKILL.md is context, never authority (internal/skill): it brings no code and no tool;
 * - a plugin's code runs in the sandbox (QuickJS or WebAssembly, internal/plugin and internal/sandbox),
 *   and may call only the base tools its manifest's `uses` lists, each through the same gate the
 *   model's own calls meet;
 * - an MCP server is dialled over the network (internal/mcp: an address, no process of its own), and
 *   each tool it lists is a node of the tree, at Ask in Chat unless it declares that it only reads
 *   (workspace/policy.go `mcpTool`).
 */
export interface KindInfo {
  label: string;
  plural: string;
  short: string;
  meaning: string;
}

export const KINDS: Record<Kind, KindInfo> = {
  skill: {
    label: 'Skill',
    plural: 'Skills',
    short: 'skill',
    meaning: 'Instructions the assistant follows. No code: it only shapes how the assistant uses the tools it has.',
  },
  plugin: {
    label: 'Plugin',
    plural: 'Plugins',
    short: 'plugin',
    meaning:
      'Code that runs in Nocturn’s sandbox. It can call only the tools its manifest names, and each call still meets your permission tree.',
  },
  mcp: {
    label: 'MCP server',
    plural: 'MCP servers',
    short: 'mcp',
    meaning:
      'A service Nocturn connects to. Each of its tools is a place in your permission tree; in Chat, one that can change anything asks first.',
  },
};

/** The kinds in the order a filter offers them: what is simplest first. */
export const KIND_ORDER: readonly Kind[] = ['skill', 'plugin', 'mcp'];

/** What an extension is, first: a server before a plugin before a skill. A plugin with the skill that
    teaches its tools is a plugin; its skill is what it brings. */
export function primaryKind(kinds: readonly Kind[]): Kind | undefined {
  return ORDER.find((k) => kinds.includes(k));
}

/** The short word in a row's first column. */
export function kindWord(kinds: readonly Kind[]): string {
  const k = primaryKind(kinds);
  return k ? KINDS[k].short : '';
}

/** "Plugin + skill": what an extension brings, in words. */
export function carriesWords(kinds: readonly Kind[]): string {
  const words = ORDER.filter((k) => kinds.includes(k)).map((k, i) =>
    i === 0 ? KINDS[k].label : KINDS[k].label.toLowerCase(),
  );
  return words.join(' + ');
}

/** The one line that says what it is: its kind's meaning, and that it comes with instructions when a
    skill rides along with a plugin or a server. */
export function meaningOf(kinds: readonly Kind[]): string {
  const k = primaryKind(kinds);
  if (!k) return '';
  const rides = k !== 'skill' && kinds.includes('skill');
  return rides
    ? `${KINDS[k].meaning} It comes with instructions that teach the assistant its tools.`
    : KINDS[k].meaning;
}

export function toolsWord(n: number): string {
  return n === 1 ? '1 tool' : `${n} tools`;
}

/** The one thing an installed row needs and can be done here, if anything. A sign-in that cannot
    finish here is no key: its row says where it can. */
export function needOf(item: Installed, signIn: SignInFrom = 'here'): Need | null {
  switch (item.server?.state) {
    case 'needs auth':
      return signIn === 'here' ? 'sign-in' : null;
    case 'failed':
      return 'retry';
    default:
      return null;
  }
}

/** The state of an installed row as an LED cell; null when the row shows an action instead. */
export function cellOf(item: Installed, signIn: SignInFrom = 'here'): Cell | null {
  if (needOf(item, signIn)) return null;
  if (item.server?.state === 'needs auth') return { state: 'ask', word: 'sign in' };
  if (item.server?.state === 'connecting') return { state: 'ask', word: 'connecting' };
  if (!item.server && !item.plugin && item.skill && !item.skill.enabled) return { state: 'off', word: 'off' };
  return { state: 'allow', word: 'on' };
}

/** The second line of an installed row. */
export function installedSub(item: Installed): string {
  const server = item.server;
  if (server) {
    switch (server.state) {
      case 'connected':
        return `${toolsWord(server.tools)} · connected`;
      case 'needs auth':
        return 'Sign in to use it';
      case 'failed':
        return 'Did not connect';
      default:
        return 'Connecting…';
    }
  }
  // The kind column says what it is; the line says what it brings, or what it does.
  if (item.plugin)
    return item.skill ? `${toolsWord(item.plugin.tools)} · with instructions` : toolsWord(item.plugin.tools);
  return item.skill?.description ?? '';
}

export function entryKinds(e: LibraryEntry): Kind[] {
  return ORDER.filter((k) => e.carries.includes(k));
}

/** Whether the filter lets these kinds through: by what it is first, as its card and its row say it
    (a plugin with a skill is a plugin, never also a skill). */
export function passes(kinds: readonly Kind[], filter: KindFilter): boolean {
  return filter === 'all' || primaryKind(kinds) === filter;
}

/** Whether text matches the search, ignoring case. */
export function matches(query: string, ...fields: (string | undefined)[]): boolean {
  const q = query.trim().toLowerCase();
  return !q || fields.some((f) => f?.toLowerCase().includes(q));
}

/** The host of an address; an address that does not parse is shown whole. */
export function hostOf(url: string): string {
  try {
    return new URL(url).host;
  } catch {
    return url;
  }
}

/** A SKILL.md as the person reads it: without the preamble, whose name and description are already
    the page's header. */
export function stripFrontmatter(text: string): string {
  const m = /^---\r?\n[\s\S]*?\r?\n---[ \t]*(?:\r?\n|$)/.exec(text);
  return (m ? text.slice(m[0].length) : text).replace(/^\s+/, '');
}

/** The `name:` of a skill's preamble: the identity the daemon files it under. */
export function frontmatterName(text: string): string | null {
  const m = /^---\r?\n([\s\S]*?)\r?\n---/.exec(text);
  const line = m?.[1].split('\n').find((l) => l.startsWith('name:'));
  return line
    ? line
        .slice(5)
        .trim()
        .replace(/^["']|["']$/g, '') || null
    : null;
}

/** The catalog entry's installed counterpart: same folder, or the skill's own name. */
export function installedFor(entry: LibraryEntry, installed: readonly Installed[]): Installed | undefined {
  const name = entry.skill ? frontmatterName(entry.skill) : null;
  return installed.find((i) => i.id === entry.id || (name !== null && i.skill?.name === name));
}

/** One line of "what it will be allowed", in the tree's words. */
export interface Grant {
  lead: string;
  code?: string;
  sub?: string;
  cell: Cell;
  /** The line is Chat's cell at its tools, which a page that lists the tools shows on each of them. */
  tools?: true;
}

/** What installing asks for, from what the catalog says about the entry. */
export function grantsOf(e: LibraryEntry): Grant[] {
  const out: Grant[] = [];
  // Where its code may go: the hosts it declares, and those a credential of it rides to.
  const hosts = [...new Set([...(e.reach ?? []), ...(e.hosts ?? [])])].join(', ');
  const carries = (k: Kind) => e.carries.includes(k);
  if (carries('plugin')) {
    for (const use of e.uses ?? []) {
      out.push({
        lead: 'Its own code:',
        code: use,
        sub: hosts ? `only ${hosts}` : undefined,
        cell: { state: 'allow', word: 'allow' },
      });
    }
    if ((e.uses ?? []).length === 0) {
      out.push({ lead: 'Its own code', sub: 'computes only, reaches nowhere', cell: { state: 'off', word: 'off' } });
    }
    if (hosts && (e.scopes ?? []).length) {
      out.push({
        lead: 'Secret',
        code: `${e.id}-oauth`,
        sub: `only to ${hosts}`,
        cell: { state: 'allow', word: 'allow' },
      });
    }
  }
  if (carries('mcp')) {
    out.push({
      lead: 'Server',
      code: e.id,
      sub: e.url ? `dials ${hostOf(e.url)}` : undefined,
      cell: { state: 'allow', word: 'allow' },
    });
    if ((e.scopes ?? []).length) {
      out.push({
        lead: 'Signing in',
        sub: `asks for ${(e.scopes ?? []).join(', ')}`,
        cell: { state: 'ask', word: 'ask' },
      });
    }
  }
  const tools = e.tools?.length;
  if (carries('plugin') || carries('mcp')) {
    out.push({
      lead: tools ? (tools === 1 ? 'Chat: the tool' : `Chat: the ${tools} tools`) : 'Chat: its tools',
      sub: carries('mcp') ? 'One that only reads is allowed; you can change this after' : 'You can change this after',
      cell: chatCell(e),
      tools: true,
    });
  }
  return out;
}

/**
 * The cell a chat will hold at the tools an entry brings, as the daemon says it: each listed tool's
 * (`toolInfo[].chat`) and a server's (`serverChat`, its tools are listed once connected), both from
 * the workspace's default layer (`workspace.ChatDefault`), so the review shows what installing gives
 * and nothing here guesses it. Tools that differ say so (`per tool`); a daemon that says nothing is
 * shown the cautious `ask`.
 */
export function chatCell(e: LibraryEntry): Cell {
  const said = new Set<string>();
  for (const t of e.toolInfo ?? []) if (t.chat) said.add(t.chat);
  if (e.serverChat) said.add(e.serverChat);
  if (said.size > 1) return { state: 'ask', word: 'per tool' };
  const [cell] = said;
  switch (cell) {
    case 'allow':
      return { state: 'allow', word: 'allow' };
    case 'off':
      return { state: 'off', word: 'off' };
  }
  return { state: 'ask', word: 'ask' };
}

/** What signing in to a server takes, where it is: a key, or the sentence that says where. */
function signInTodo(item: Installed, signIn: SignInFrom): Todo {
  const auth = `nocturn auth ${item.id}`;
  switch (signIn) {
    case 'here':
      return { text: `Sign in to ${item.title}`, action: 'sign-in' };
    case 'server':
      return { text: `Sign in to ${item.title} by running ${auth} on the machine running Nocturn.` };
    case 'app-or-server':
      return {
        text: `A browser cannot finish signing in to ${item.title}: sign in from the Nocturn app on your phone, or run ${auth} on the machine running Nocturn.`,
      };
  }
}

/** What is left to do once it is installed. Empty when nothing is. The daemon's own words (a
    failure's error) are only ever details: the sentence says what happened and what to do. */
export function leftToDo(item: Installed, signIn: SignInFrom = 'here'): Todo[] {
  const out: Todo[] = [];
  const e = item.entry;
  if (item.server?.state === 'needs auth') out.push(signInTodo(item, signIn));
  if (item.server?.needsCredential) {
    // Its failure is the missing token; giving it one is the whole errand, and Retry would only fail again.
    out.push({ text: `${item.title} needs a token to connect`, action: 'credential' });
  } else if (item.server?.state === 'failed') {
    out.push({ text: `${item.title} did not connect.`, action: 'retry', details: item.server.note || undefined });
  }
  const settings = e?.settings ?? [];
  if (settings.length) {
    out.push({
      text: `Supply ${settings.map((s) => s.label || s.name).join(', ')} on the machine running Nocturn; it is not asked for here.`,
    });
  }
  if (item.plugin && (e?.scopes ?? []).length) {
    out.push({ text: 'Connect its account on the machine running Nocturn to finish.' });
  }
  return out;
}

/** How an installed extension stands, for the header's readout: an LED and a word. */
export interface Standing {
  state: Signal;
  word: string;
  hollow?: boolean;
}

/** A server by its handshake; a plugin is on once installed; a skill alone on or off by its switch. */
export function standingOf(item: Installed): Standing {
  switch (item.server?.state) {
    case 'connected':
      return { state: 'allow', word: 'connected' };
    case 'connecting':
      return { state: 'ask', word: 'connecting' };
    case 'needs auth':
      return { state: 'ask', word: 'needs sign-in' };
    case 'failed':
      return { state: 'danger', word: 'failed' };
  }
  if (!item.plugin && item.skill && !item.skill.enabled) return { state: 'off', word: 'off', hollow: true };
  return { state: 'allow', word: 'on' };
}

/** The groups of the permission tree an installed extension's tools sit under: its server's, its
    plugin's (`mcp/<server>`, `plugin/<plugin>`). */
export function toolGroups(item: Installed): string[] {
  return [item.server ? `mcp/${item.id}` : '', item.plugin ? `plugin/${item.id}` : ''].filter(Boolean);
}

/**
 * An installed extension's tools as the permission tree has them, each with Chat's cell, in the
 * tree's own words (`columnOf`); the target rows under a tool stay on the tool's page. Null when the
 * tree has none of its groups: a server that has not connected has listed no tools.
 */
export function treeTools(
  tree: PermissionTree,
  item: Installed,
  now: number,
  chat?: (id: string) => string,
): TreeRow[] | null {
  const groups = toolGroups(item);
  if (!groups.length) return null;
  const sections = columnOf(tree, 'chat', { showAll: true, now, chat }).sections.filter((s) => groups.includes(s.key));
  return sections.length ? sections.flatMap((s) => s.rows.filter((r) => r.pattern === null)) : null;
}

/** A tool as the tree names it: the model's name without its extension's prefix, `gmail_search` is
    `search` under `plugin/gmail` (the daemon trims it so: workspace/plugins.go). */
export function ownToolName(ext: string, tool: string): string {
  return tool.startsWith(`${ext}_`) ? tool.slice(ext.length + 1) : tool;
}

/** A size in bytes, short: `620 B`, `1.8 KB`. */
export function sizeWord(bytes: number): string {
  if (bytes < 1000) return `${bytes} B`;
  const kb = bytes / 1000;
  return `${kb < 10 ? kb.toFixed(1) : Math.round(kb)} KB`;
}
