/**
 * The workspace's permission tree (ADR-29, `.agents/docs/permissions-redesign.md`) and the commands
 * that read and change it: `permission.tree`, `permission.set`, `permission.clear`, `permission.end`,
 * an agent's request (`agent.request`, `agent.accept`) and the chat columns as the grant list
 * (`grant.list`, `grant.forget`).
 *
 * It is the concept's demo tree: the Homelab with the built-in tools (http_read, http_write and
 * mail_send with host and recipient targets), the portainer MCP server, the weather plugin and two
 * secrets from Bitwarden, and what the demo has installed (`data/extensions.ts`): the github server's
 * seven tools and the three widget plugins'. The columns are Chat, Voice, three agents, the paired remote agent device
 * (`dv-remote`, claude-desktop in `data/settings.ts`) and the two extensions' own code.
 *
 * The tree is resolved the way `internal/permtree` resolves it (`resolve.go`, `view.go`): a rule at
 * the place decides; an Off above decides, and an Ask above unless the default is Off; then the
 * default layer; Allow is never inherited (found above, it counts as Ask); a lock keeps answers from
 * allowing. Edits are refused as `ownerSet` refuses them (`workspace/permissions_edit.go`): a chat's
 * own column, a lock that allows, a target on a secret, a group or a tool without targets, a node that
 * is not there. So the app cannot show a cell the daemon would not.
 *
 * The stored rules outlive a reconnect: they are kept in the browser's storage, so a changed cell is
 * still changed when the demo daemon is made again (a reload of the page, a reconnect).
 */

import type {
  AgentRequest,
  AgentRequestTool,
  Cell,
  ClientCommand,
  Grant,
  HolderKind,
  PermissionCell,
  PermissionNode,
  PermissionRule,
  PermissionTree,
  ServerEvent,
} from '../../protocol/nocturn-protocol';
import type { DemoContext, DemoDomain } from '../demo-domain';
import { HOLDER_KINDS, holderKindOf } from '../../holders/holder-kinds';

const MINUTE = 60_000;
const HOUR = 60 * MINUTE;

const iso = (t: number): string => new Date(t).toISOString();

// ── the tree's shape ───────────────────────────────────────────────────────────

type TargetType = 'host' | 'path' | 'address' | 'glob';

interface NodeDef {
  id: string;
  type?: TargetType;
  secret?: boolean;
  from?: string;
  destinations?: string[];
}

/** One stored or default rule, as `permtree.Rule`. `until` is RFC 3339, absent for no expiry. */
export interface DemoRule {
  node: string;
  target: string;
  holder: string;
  cell: Cell;
  locked?: boolean;
  until?: string;
  source: string;
}

/** The chat whose answer gave the timed grant (`data/chat.ts`). */
export const DEMO_TICK_CHAT = 'c1a2b3c4d5e6';
/** The chat whose answer is remembered for every chat. */
const ANSWER_CHAT = 'f7e8d9c0b1a2';
/** The paired remote agent device (`data/settings.ts`). */
export const DEMO_REMOTE = 'dv-remote';

const GROUPS = [
  'builtin',
  'mcp',
  'mcp/github',
  'mcp/portainer',
  'plugin',
  'plugin/db-departures',
  'plugin/fuel-prices',
  'plugin/open-meteo',
  'plugin/weather',
  'secret',
];

/** The tools the installed github server lists (`data/extensions.ts`: seven), by what they do: the
    read-only ones (`readOnlyHint`) allowed in chat by default, the ones that write asked about. */
const GITHUB_READS = ['get_file_contents', 'list_issues', 'search_repositories'];
const GITHUB_WRITES = ['add_issue_comment', 'create_issue', 'create_pull_request', 'merge_pull_request'];

const NODES: readonly NodeDef[] = [
  { id: 'builtin/file_read' },
  { id: 'builtin/file_write', type: 'path' },
  { id: 'builtin/http_read', type: 'host' },
  { id: 'builtin/http_write', type: 'host' },
  { id: 'builtin/mail_send', type: 'address' },
  { id: 'builtin/memory_read' },
  { id: 'builtin/memory_write' },
  { id: 'builtin/notify' },
  ...[...GITHUB_READS, ...GITHUB_WRITES].map((t) => ({ id: `mcp/github/${t}` })),
  { id: 'mcp/portainer/deploy_stack' },
  { id: 'mcp/portainer/list_stacks' },
  { id: 'mcp/portainer/remove_stack' },
  // The installed widget plugins (`data/widgets.ts`), each tool without its plugin's prefix.
  { id: 'plugin/db-departures/departures' },
  { id: 'plugin/fuel-prices/stations' },
  { id: 'plugin/open-meteo/forecast' },
  { id: 'plugin/weather/forecast' },
  { id: 'secret/opnsense-api', secret: true, from: 'vault-home: OPNsense API', destinations: ['fw.home.example'] },
  {
    id: 'secret/portainer-api',
    secret: true,
    from: 'vault-home: Portainer API',
    destinations: ['portainer.home.example'],
  },
  // The office's firewall: an item of the same name in a second source, so its alias has the
  // source's name after it.
  {
    id: 'secret/opnsense-api-office',
    secret: true,
    from: 'office: OPNsense API',
    destinations: ['fw.office.example'],
  },
];

/** A second paired remote agent device (`data/settings.ts`). */
export const DEMO_REMOTE_2 = 'dv-cursor';

/** The template widgets of `data/widgets.ts`, each running under its template's column. */
const WIDGET_HOLDERS = [
  'widget:db-departures/departures',
  'widget:fuel-prices/cheapest',
  'widget:open-meteo/curve',
  'widget:open-meteo/now',
];

/** The columns, sorted as the daemon sends them: enough holders of every kind that the matrix has
    to fold them (six agents, four widget definitions, two watches, two devices, two extensions). */
export const DEMO_HOLDERS = [
  'chat',
  'voice',
  'agent:backup',
  'agent:inbox-triage',
  'agent:mail-morning',
  'agent:morning-briefing',
  'agent:photo-sorter',
  'agent:weekly-review',
  `remote:${DEMO_REMOTE}`,
  `remote:${DEMO_REMOTE_2}`,
  'ext:portainer',
  'ext:weather',
  ...WIDGET_HOLDERS,
  'watch:fuel-below',
  'watch:parcel',
].sort(byBytes);

const def = (holder: string, node: string, cell: Cell, target = ''): DemoRule => ({
  node,
  target,
  holder,
  cell,
  source: 'default',
});

/**
 * The lowest layer, computed in the daemon from the Kinds' specs and never stored (permissions.md,
 * "Defaults"). Agents and remote devices have nothing; voice has the old cage's read tools and is
 * off everywhere else; the weather plugin's own code may read every host its manifest `uses`.
 */
const DEFAULTS: readonly DemoRule[] = [
  def('chat', 'builtin/file_read', 'allow'),
  def('chat', 'builtin/file_write', 'ask'),
  def('chat', 'builtin/http_read', 'ask'),
  def('chat', 'builtin/http_write', 'ask'),
  def('chat', 'builtin/mail_send', 'ask'),
  def('chat', 'builtin/memory_read', 'allow'),
  def('chat', 'builtin/memory_write', 'allow'),
  def('chat', 'builtin/notify', 'allow'),
  ...GITHUB_READS.map((t) => def('chat', `mcp/github/${t}`, 'allow')),
  ...GITHUB_WRITES.map((t) => def('chat', `mcp/github/${t}`, 'ask')),
  def('chat', 'mcp/portainer/deploy_stack', 'ask'),
  def('chat', 'mcp/portainer/list_stacks', 'allow'),
  def('chat', 'mcp/portainer/remove_stack', 'ask'),
  def('chat', 'plugin/db-departures/departures', 'allow'),
  def('chat', 'plugin/fuel-prices/stations', 'allow'),
  def('chat', 'plugin/open-meteo/forecast', 'allow'),
  def('chat', 'plugin/weather/forecast', 'allow'),
  def('chat', 'secret/opnsense-api', 'ask'),
  def('chat', 'secret/portainer-api', 'ask'),
  def('chat', 'secret/opnsense-api-office', 'ask'),
  def('voice', 'builtin', 'off'),
  def('voice', 'mcp', 'off'),
  def('voice', 'plugin', 'off'),
  def('voice', 'secret', 'off'),
  def('voice', 'builtin/file_read', 'allow'),
  def('voice', 'builtin/http_read', 'ask'),
  def('voice', 'builtin/memory_read', 'allow'),
  def('voice', 'builtin/notify', 'allow'),
  def('ext:weather', 'builtin/http_read', 'allow', '*'),
];

const owner = (holder: string, node: string, cell: Cell, target = '', locked = false): DemoRule => ({
  node,
  target,
  holder,
  cell,
  ...(locked ? { locked } : {}),
  source: 'owner',
});

/** The rules the demo starts with: what the owner set, what answers remembered, one timed grant. */
export function demoRules(now: number): DemoRule[] {
  return [
    owner('chat', 'builtin/http_read', 'allow', '*.home.example'),
    {
      node: 'builtin/http_read',
      target: 'api.example-flights.com',
      holder: 'chat',
      cell: 'allow',
      source: `answer in chat ${ANSWER_CHAT}`,
    },
    {
      node: 'builtin/http_read',
      target: 'github.com',
      holder: `chat:${DEMO_TICK_CHAT}`,
      cell: 'allow',
      until: iso(now + 68 * MINUTE),
      source: `answer in chat ${DEMO_TICK_CHAT}`,
    },
    owner('chat', 'builtin/http_write', 'ask', '', true),
    owner('chat', 'builtin/mail_send', 'allow', 'me@example.org'),
    owner('voice', 'builtin/mail_send', 'ask', 'me@example.org'),
    // github: the owner lets chat open issues without asking and never merge; one chat may comment
    // for a while.
    owner('chat', 'mcp/github/create_issue', 'allow'),
    owner('chat', 'mcp/github/merge_pull_request', 'off'),
    {
      node: 'mcp/github/add_issue_comment',
      target: '',
      holder: `chat:${DEMO_TICK_CHAT}`,
      cell: 'allow',
      until: iso(now + 40 * MINUTE),
      source: `answer in chat ${DEMO_TICK_CHAT}`,
    },
    owner('chat', 'mcp/portainer/deploy_stack', 'ask', '', true),
    owner('chat', 'mcp/portainer/remove_stack', 'off'),
    owner('agent:backup', 'builtin/file_read', 'allow'),
    owner('agent:backup', 'builtin/http_read', 'allow', '*.home.example'),
    owner('agent:morning-briefing', 'builtin/http_read', 'allow', '*'),
    owner('agent:morning-briefing', 'builtin/memory_read', 'allow'),
    owner('agent:morning-briefing', 'builtin/memory_write', 'allow'),
    owner('agent:morning-briefing', 'builtin/notify', 'allow'),
    owner('agent:inbox-triage', 'builtin/notify', 'allow'),
    owner('agent:mail-morning', 'builtin/memory_read', 'allow'),
    owner('agent:mail-morning', 'builtin/mail_send', 'ask', 'me@example.org'),
    owner('agent:photo-sorter', 'builtin/file_read', 'allow'),
    owner('agent:photo-sorter', 'builtin/file_write', 'ask', 'photos/*'),
    owner('agent:weekly-review', 'builtin/memory_read', 'allow'),
    owner('agent:weekly-review', 'builtin/notify', 'ask'),
    owner(`remote:${DEMO_REMOTE}`, 'mcp/portainer/list_stacks', 'allow'),
    owner(`remote:${DEMO_REMOTE_2}`, 'mcp/github/get_file_contents', 'allow'),
    owner(`remote:${DEMO_REMOTE_2}`, 'mcp/github/list_issues', 'allow'),
    owner(`remote:${DEMO_REMOTE_2}`, 'mcp/github/create_issue', 'ask'),
    // What accepting each widget's and watch's request wrote: the source it refreshes from, and a
    // watch's notify, which it calls without anyone watching.
    owner('widget:db-departures/departures', 'plugin/db-departures/departures', 'allow'),
    owner('widget:fuel-prices/cheapest', 'plugin/fuel-prices/stations', 'allow'),
    owner('widget:open-meteo/curve', 'plugin/open-meteo/forecast', 'allow'),
    owner('widget:open-meteo/now', 'plugin/open-meteo/forecast', 'allow'),
    owner('watch:fuel-below', 'plugin/fuel-prices/stations', 'allow'),
    owner('watch:fuel-below', 'builtin/notify', 'allow'),
    owner('watch:parcel', 'builtin/http_read', 'allow', 'api.dhl.com'),
    owner('watch:parcel', 'builtin/notify', 'allow'),
    {
      node: 'secret/portainer-api',
      target: '',
      holder: 'ext:portainer',
      cell: 'allow',
      source: 'installed with portainer',
    },
  ];
}

/**
 * What each agent's `tools:` asks for, and the cell accepting it gives each tool (its Kind's rule for
 * an unwatched run). backup asks for two tools it has not been given; inbox-triage for one, as its
 * roster entry says (`data/automations.ts`).
 */
const REQUESTS: Readonly<Record<string, Readonly<Record<string, Cell>>>> = {
  backup: { file_read: 'allow', http_read: 'ask', http_write: 'ask', mail_send: 'ask' },
  'inbox-triage': { http_read: 'ask', notify: 'allow' },
  'morning-briefing': { http_read: 'ask', memory_read: 'allow', memory_write: 'allow', notify: 'allow' },
  'mail-morning': { mail_send: 'ask', memory_read: 'allow' },
  'photo-sorter': { file_read: 'allow', file_write: 'ask' },
  'weekly-review': { memory_read: 'allow', notify: 'allow' },
};

// ── keeping the stored rules ───────────────────────────────────────────────────

const STORE_KEY = 'nocturn.demo.permissions';
/** A kept state older than this is the demo of another day: it starts again from the seed. */
const STORE_TTL_MS = 12 * HOUR;

interface Kept {
  at: number;
  rules: DemoRule[];
}

function storage(): Storage | null {
  try {
    return globalThis.localStorage ?? null;
  } catch {
    return null;
  }
}

function load(now: number): DemoRule[] | null {
  try {
    const raw = storage()?.getItem(STORE_KEY);
    if (!raw) return null;
    const kept = JSON.parse(raw) as Kept;
    if (!Array.isArray(kept.rules) || typeof kept.at !== 'number' || now - kept.at > STORE_TTL_MS) return null;
    return kept.rules;
  } catch {
    return null;
  }
}

function save(rules: DemoRule[], now: number): void {
  try {
    storage()?.setItem(STORE_KEY, JSON.stringify({ at: now, rules } satisfies Kept));
  } catch {
    /* a private window: the change holds until the daemon is made again */
  }
}

/** Forget the kept rules, so the next daemon starts from the seed (tests, a reset). */
export function resetDemoPermissions(): void {
  try {
    storage()?.removeItem(STORE_KEY);
  } catch {
    /* nothing kept */
  }
}

// ── resolving, as internal/permtree does ───────────────────────────────────────

const RANK: Record<Cell, number> = { off: 1, ask: 2, allow: 3 };

function parent(id: string): string {
  const i = id.lastIndexOf('/');
  return i < 0 ? '' : id.slice(0, i);
}

function base(id: string): string {
  return id.slice(id.lastIndexOf('/') + 1);
}

function chatOf(holder: string): string {
  return holder.startsWith('chat:') ? holder.slice('chat:'.length) : '';
}

function chain(holder: string): string[] {
  return chatOf(holder) ? [holder, 'chat'] : [holder];
}

const isAnswer = (source: string): boolean => source.startsWith('answer in chat ');

/** A place: a node, and with `target` set, the level of its target patterns that equal it. */
interface Place {
  node: string;
  target?: string;
}

interface Found {
  rule: DemoRule;
  exact: boolean;
}

interface Effect {
  cell: Cell;
  origin: PermissionCell['origin'];
  node?: string;
  target?: string;
  until?: string;
  source?: string;
}

class Resolver {
  constructor(
    private readonly stored: DemoRule[],
    private readonly now: number,
  ) {}

  private expired(r: DemoRule): boolean {
    return r.until !== undefined && Date.parse(r.until) <= this.now;
  }

  private storedAt(node: string): DemoRule[] {
    return this.stored.filter((r) => r.node === node);
  }

  private defaultsAt(holders: string[], node: string): DemoRule[] {
    return DEFAULTS.filter((r) => r.node === node && holders.includes(r.holder) && !chatOf(r.holder));
  }

  /** A lock on the place or above it, or on a target pattern of the node that equals the target. */
  private locked(holders: string[], p: Place): boolean {
    const covers = (r: DemoRule, node: string): boolean =>
      !!r.locked && (r.target === '' || (node === p.node && p.target !== undefined && r.target === p.target));
    for (let node = p.node; node !== ''; node = parent(node)) {
      if (this.storedAt(node).some((r) => covers(r, node))) return true;
      if (this.defaultsAt(holders, node).some((r) => covers(r, node))) return true;
    }
    return false;
  }

  /** The deciding rule at one level: per holder its most restrictive, Off from any holder first. */
  private cellAt(
    rules: DemoRule[],
    holders: string[],
    locked: boolean,
    at: (r: DemoRule) => boolean,
  ): DemoRule | undefined {
    const best: DemoRule[] = [];
    for (const h of holders) {
      let pick: DemoRule | undefined;
      for (const r of rules) {
        if (r.holder !== h || !at(r) || this.expired(r) || (locked && r.cell === 'allow' && isAnswer(r.source))) {
          continue;
        }
        if (!pick || RANK[r.cell] < RANK[pick.cell]) pick = r;
      }
      if (pick) best.push(pick);
    }
    return best.find((r) => r.cell === 'off') ?? best[0];
  }

  private walk(rules: (node: string) => DemoRule[], holders: string[], p: Place, locked: boolean): Found | undefined {
    if (p.target !== undefined) {
      const r = this.cellAt(rules(p.node), holders, locked, (x) => x.target !== '' && x.target === p.target);
      if (r) return { rule: r, exact: true };
    }
    for (let node = p.node; node !== ''; node = parent(node)) {
      const r = this.cellAt(rules(node), holders, locked, (x) => x.target === '');
      if (r) return { rule: r, exact: p.target === undefined && node === p.node };
    }
    return undefined;
  }

  private resolve(holder: string, p: Place): Effect {
    const holders = chain(holder);
    const locked = this.locked(holders, p);
    const s = this.walk((n) => this.storedAt(n), holders, p, locked);
    const d = this.walk((n) => this.defaultsAt(holders, n), holders, p, locked);
    if (s && (s.exact || s.rule.cell === 'off')) return effect(s, false);
    if (s && s.rule.cell === 'ask') return d && capped(d) === 'off' ? effect(d, true) : effect(s, false);
    if (d) return effect(d, true);
    if (s) return effect(s, false);
    return { cell: 'off', origin: 'none' };
  }

  private patterns(holders: string[], node: string): string[] {
    const seen = new Set<string>();
    for (const h of holders) {
      const c = chain(h);
      for (const r of [...this.storedAt(node), ...this.defaultsAt(c, node)]) {
        if (r.target !== '' && !this.expired(r) && c.includes(r.holder)) seen.add(r.target);
      }
    }
    for (const r of this.storedAt(node)) {
      if (chatOf(r.holder) && r.target !== '' && !this.expired(r)) seen.add(r.target);
    }
    return [...seen].sort(byBytes);
  }

  /** The places a caged holder reaches (`permtree.Tree.reaches`): every node its own column names in
      either layer, and the groups above them; null for a holder that reaches everywhere. */
  private reach(holder: string): Set<string> | null {
    const kind = holderKindOf(holder);
    if (!kind || !HOLDER_KINDS[kind].caged) return null;
    const at = new Set<string>();
    for (const r of [...DEFAULTS, ...this.stored]) {
      if (r.holder !== holder || this.expired(r)) continue;
      for (let n = r.node; n; n = parent(n)) at.add(n);
    }
    return at;
  }

  private cells(holders: string[], p: Place, pattern: string, lockedHere: boolean): PermissionCell[] {
    return holders.map((h) => {
      const e = this.resolve(h, p);
      const c: PermissionCell = { holder: h, cell: e.cell, origin: e.origin, where: '' };
      const reach = this.reach(h);
      if (reach && !reach.has(p.node)) c.beyond = true;
      if (e.source) c.source = e.source;
      if (e.node) c.node = e.node;
      if (e.target) c.target = e.target;
      if (e.until) c.until = e.until;
      if (h === 'chat') {
        const ticks = this.storedAt(p.node)
          .filter((r) => chatOf(r.holder) && r.target === pattern && !this.expired(r) && r.until)
          .map((r) => ({ chat: chatOf(r.holder), until: r.until as string }))
          .sort((a, b) => byBytes(a.chat, b.chat));
        if (ticks.length) c.ticks = ticks;
      }
      c.where = where(c, lockedHere);
      return c;
    });
  }

  /** The tree for the holders, as `permtree.Tree.View` and `view.PermissionTreeOf` render it. */
  view(holders: string[]): PermissionTree {
    const ids = [...GROUPS, ...NODES.map((n) => n.id)];
    const children = new Map<string, string[]>();
    for (const id of ids) children.set(parent(id), [...(children.get(parent(id)) ?? []), id]);
    const build = (id: string): PermissionNode => {
      const n = NODES.find((x) => x.id === id);
      const row: PermissionNode = { id, name: base(id), kind: 'group', cells: [] };
      if (n) {
        row.kind = n.secret ? 'secret' : 'tool';
        if (n.type) row.type = n.type;
        if (n.from) row.from = n.from;
        if (n.destinations) row.destinations = [...n.destinations];
      }
      const locked = this.locked(['chat'], { node: id });
      if (locked) row.locked = true;
      row.cells = this.cells(holders, { node: id }, '', locked);
      const kids = [...(children.get(id) ?? [])].sort(byBytes).map(build);
      if (n?.type) {
        for (const pat of this.patterns(holders, id)) {
          const pp: Place = { node: id, target: pat };
          const pl = this.locked(['chat'], pp);
          kids.push({
            id,
            name: pat,
            kind: 'target',
            pattern: pat,
            ...(pl ? { locked: true } : {}),
            cells: this.cells(holders, pp, pat, pl),
          });
        }
      }
      if (kids.length) row.children = kids;
      return row;
    };
    return {
      holders: holders.map((id) => ({ id, kind: holderKindOf(id) ?? ('' as HolderKind) })),
      nodes: [...(children.get('') ?? [])].sort(byBytes).map(build),
    };
  }
}

function capped(f: Found): Cell {
  return !f.exact && f.rule.cell === 'allow' ? 'ask' : f.rule.cell;
}

function effect(f: Found, isDefault: boolean): Effect {
  const e: Effect = { cell: capped(f), origin: 'set', source: f.rule.source };
  if (f.rule.until) e.until = f.rule.until;
  if (isDefault) e.origin = 'default';
  else if (!f.exact) e.origin = 'inherited';
  else if (f.rule.until) e.origin = 'timed';
  if (isDefault || !f.exact) {
    e.node = f.rule.node;
    if (f.rule.target) e.target = f.rule.target;
  }
  return e;
}

function byBytes(a: string, b: string): number {
  return a < b ? -1 : a > b ? 1 : 0;
}

/** HH:MM in local time, as Go's `Local().Format("15:04")`. */
function hhmm(at: string): string {
  const d = new Date(at);
  return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
}

/** The cell's origin in words, as `view.Where` writes it. */
function where(c: PermissionCell, locked: boolean): string {
  const parts: string[] = [];
  switch (c.origin) {
    case 'set':
      parts.push(`set by ${c.source || 'owner'}`);
      break;
    case 'timed':
      parts.push(`timed until ${hhmm(c.until as string)}`);
      break;
    case 'inherited':
      parts.push(`inherited from ${!c.node ? 'above' : c.target ? `${c.node} [${c.target}]` : c.node}`);
      break;
    case 'default':
      parts.push('default');
      break;
    default:
      parts.push('nothing says otherwise');
  }
  for (const t of c.ticks ?? []) parts.push(`timed until ${hhmm(t.until)} in chat ${t.chat}`);
  if (locked) parts.push('locked');
  return parts.join(', ');
}

// ── the owner's edits, refused as ownerSet refuses them ─────────────────────────

const HOLDER_PREFIXES = ['chat:', 'agent:', 'remote:', 'ext:'];

function holderError(holder: string): string | null {
  if (holder === 'chat' || holder === 'voice') return null;
  const prefix = HOLDER_PREFIXES.find((p) => holder.startsWith(p));
  if (!prefix) return `permtree: unknown holder "${holder}"`;
  if (!validName(holder.slice(prefix.length))) return `permtree: holder "${holder}" has no usable name`;
  if (prefix === 'chat:') {
    return "a chat's own column holds only what its answers set for a while; set chat for every chat";
  }
  return null;
}

function validName(s: string): boolean {
  return s !== '' && ![...s].some((ch) => ch <= ' ' || ch === '\x7f');
}

function placeOf(r: DemoRule): string {
  return r.target ? `${r.node} [${r.target}] for ${r.holder}` : `${r.node} for ${r.holder}`;
}

/** Why the owner cannot set a rule, or null. */
function refusal(r: DemoRule): string | null {
  const h = holderError(r.holder);
  if (h) return h;
  if (r.target !== '' && r.node.startsWith('secret/')) {
    return `permtree: ${placeOf(r)}: a secret has destinations, not target patterns`;
  }
  if (r.target !== '' && !validName(r.target)) {
    return `permtree: ${placeOf(r)}: target pattern carries space or control characters`;
  }
  if (r.locked && r.cell === 'allow') return `permtree: ${placeOf(r)}: a lock holds Off or Ask, without expiry`;
  const n = NODES.find((x) => x.id === r.node);
  if (n) {
    return r.target !== '' && !n.type
      ? `permtree: ${r.node} has no targets (it is decided by its name), so a target pattern "${r.target}" has no place`
      : null;
  }
  if (GROUPS.includes(r.node)) {
    return r.target !== '' ? `permtree: ${r.node} is a group; target patterns sit under a tool` : null;
  }
  return `permtree: no node "${r.node}" in the tree`;
}

/** What the owner is told about an Allow on a tool with targets that names none (`AllowWarning`). */
function allowWarning(r: DemoRule): string | undefined {
  const n = NODES.find((x) => x.id === r.node);
  if (!n?.type || r.target !== '' || r.cell !== 'allow') return undefined;
  return `allow on ${n.id} covers no target (it takes ${n.type} patterns): allow on "*" for every one`;
}

function wireRule(r: DemoRule): PermissionRule {
  return {
    node: r.node,
    ...(r.target ? { target: r.target } : {}),
    holder: r.holder,
    cell: r.cell,
    ...(r.locked ? { locked: true } : {}),
    ...(r.until ? { until: r.until } : {}),
    source: r.source,
  };
}

function samePlace(a: DemoRule, b: DemoRule): boolean {
  return a.node === b.node && a.target === b.target && a.holder === b.holder;
}

// ── the domain ─────────────────────────────────────────────────────────────────

export function permissionsDomain(ctx: DemoContext): DemoDomain {
  let rules: DemoRule[] = load(ctx.now()) ?? demoRules(ctx.now());

  const send = (e: ServerEvent): void => ctx.soon(e);
  const fail = (text: string): void => send({ type: 'error', text });
  const live = (r: DemoRule): boolean => !(r.until && Date.parse(r.until) <= ctx.now());

  /** Store the rules and tell every device; each asks for the tree again. */
  function change(next: DemoRule[]): void {
    rules = next.filter(live);
    save(rules, ctx.now());
    send({ type: 'permission.changed', ws: ctx.ws });
  }

  function set(cmd: Extract<ClientCommand, { cmd: 'permission.set' }>): void {
    if (cmd.cell !== 'allow' && cmd.cell !== 'ask' && cmd.cell !== 'off') {
      fail('permission.set: cell must be allow, ask or off');
      return;
    }
    const r: DemoRule = {
      node: cmd.node,
      target: cmd.target ?? '',
      holder: cmd.holder,
      cell: cmd.cell,
      ...(cmd.lock ? { locked: true } : {}),
      source: 'owner',
    };
    const why = refusal(r);
    if (why) {
      fail(`permission.set: ${why}`);
      return;
    }
    const warn = allowWarning(r);
    send({ type: 'permission.saved', ws: ctx.ws, rule: wireRule(r), ...(warn ? { warn } : {}) });
    change([...rules.filter((o) => !samePlace(o, r)), r]);
  }

  function clear(cmd: Extract<ClientCommand, { cmd: 'permission.clear' }>): void {
    if (!cmd.node) {
      fail('bad permission.clear');
      return;
    }
    const why = holderError(cmd.holder);
    if (why) {
      fail(`permission.clear: ${why}`);
      return;
    }
    const target = cmd.target ?? '';
    change(rules.filter((o) => !(o.node === cmd.node && o.target === target && o.holder === cmd.holder)));
  }

  function end(cmd: Extract<ClientCommand, { cmd: 'permission.end' }>): void {
    if (!cmd.node || !cmd.chat) {
      fail('bad permission.end');
      return;
    }
    const target = cmd.target ?? '';
    const holder = `chat:${cmd.chat}`;
    change(rules.filter((o) => !(o.node === cmd.node && o.target === target && o.holder === holder)));
  }

  /** An agent's request beside what its column holds (`view.AgentRequestOf`). */
  function request(name: string): AgentRequest {
    const asked = REQUESTS[name] ?? {};
    const requested = Object.keys(asked).sort(byBytes);
    const has = new Map<string, Cell>();
    for (const r of rules) {
      if (r.holder !== `agent:${name}` || !r.node.startsWith('builtin/')) continue;
      const tool = r.node.slice('builtin/'.length);
      const c = has.get(tool);
      if (!c || RANK[r.cell] < RANK[c]) has.set(tool, r.cell);
    }
    const names = [...new Set([...requested, ...has.keys()])].sort(byBytes);
    return {
      agent: name,
      tools: names.map((tool) => {
        const t: AgentRequestTool = { tool };
        if (requested.includes(tool)) {
          t.requested = true;
          t.proposed = asked[tool];
          if (!has.has(tool)) t.pending = true;
        }
        const c = has.get(tool);
        if (c) t.has = c;
        return t;
      }),
    };
  }

  /** Accept a request (`Workspace.AcceptAgent`): every requested tool gets the proposed cell, or the
      owner's from `cells`, replacing what the agent had at that tool. */
  function accept(name: string, cells: Record<string, Cell> = {}): void {
    const asked = REQUESTS[name];
    if (!asked) {
      fail(`agent.accept: workspace "${ctx.ws}": no agent "${name}"`);
      return;
    }
    for (const [tool, c] of Object.entries(cells).sort(([a], [b]) => byBytes(a, b))) {
      if (c !== 'allow' && c !== 'ask' && c !== 'off') {
        fail(`agent.accept: cell of ${tool} must be allow, ask or off`);
        return;
      }
      if (!(tool in asked)) {
        fail(`agent.accept: agent "${name}" did not request "${tool}"`);
        return;
      }
    }
    const holder = `agent:${name}`;
    const accepted = Object.keys(asked)
      .sort(byBytes)
      .map((tool): DemoRule => {
        const node = `builtin/${tool}`;
        const cell = cells[tool] ?? asked[tool];
        // Allow on a tool with targets is the explicit "*"; an Ask or an Off holds from the node.
        const typed = !!NODES.find((n) => n.id === node)?.type;
        return { node, target: typed && cell === 'allow' ? '*' : '', holder, cell, source: 'owner' };
      });
    let next = rules;
    for (const a of accepted) {
      next = next.filter((o) => !(o.holder === a.holder && o.node === a.node && (o.target === '' || o.target === '*')));
    }
    rules = [...next, ...accepted].filter(live);
    save(rules, ctx.now());
    send({ type: 'agent.request', ws: ctx.ws, request: request(name) });
    send({ type: 'permission.changed', ws: ctx.ws });
  }

  /** The chat columns' rules, sorted as the daemon sorts them (node, target, chat). */
  function grants(): Grant[] {
    return rules
      .filter((r) => (r.holder === 'chat' || chatOf(r.holder)) && live(r))
      .map((r) => ({
        node: r.node,
        ...(r.target ? { target: r.target } : {}),
        ...(chatOf(r.holder) ? { chat: chatOf(r.holder) } : {}),
        cell: r.cell,
        ...(r.until ? { until: r.until } : {}),
        source: r.source,
      }))
      .sort(
        (a, b) =>
          byBytes(a.node, b.node) || byBytes(a.target ?? '', b.target ?? '') || byBytes(a.chat ?? '', b.chat ?? ''),
      );
  }

  return {
    handle(cmd) {
      switch (cmd.cmd) {
        case 'permission.tree':
          send({ type: 'permission.tree', ws: ctx.ws, tree: new Resolver(rules, ctx.now()).view(DEMO_HOLDERS) });
          return true;
        case 'permission.set':
          set(cmd);
          return true;
        case 'permission.clear':
          clear(cmd);
          return true;
        case 'permission.end':
          end(cmd);
          return true;
        case 'agent.request':
          if (REQUESTS[cmd.name]) send({ type: 'agent.request', ws: ctx.ws, request: request(cmd.name) });
          else fail(`agent.request: workspace "${ctx.ws}": no agent "${cmd.name}"`);
          return true;
        case 'agent.accept':
          accept(cmd.name, cmd.cells);
          return true;
        case 'grant.list':
          send({ type: 'grant.list', ws: ctx.ws, items: grants() });
          return true;
        case 'grant.forget': {
          const holder = cmd.chat ? `chat:${cmd.chat}` : 'chat';
          const target = cmd.target ?? '';
          change(rules.filter((r) => !(r.node === cmd.node && r.target === target && r.holder === holder)));
          send({ type: 'grant.list', ws: ctx.ws, items: grants() });
          return true;
        }
      }
      return false;
    },
  };
}
