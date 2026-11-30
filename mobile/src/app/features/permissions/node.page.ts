import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  input,
  linkedSignal,
  signal,
} from '@angular/core';
import { AlertController, IonContent, IonModal } from '@ionic/angular/standalone';
import type { Cell, PermissionCell, PermissionNode } from '../../core/protocol/nocturn-protocol';
import { AuthService } from '../../core/services/auth.service';
import { ChatListService } from '../../core/services/chat-list.service';
import { ConnectionService } from '../../core/services/connection.service';
import { PermissionTreeService } from '../../core/services/permission-tree.service';
import {
  confirmDestructive,
  NButton,
  NFact,
  NLed,
  NLedCell,
  NNote,
  NPageHeader,
  NPageBody,
  NRow,
  NSectionHead,
  NSelect,
  NSheet,
  NState,
  NSwitch3,
  NToggle,
  NTrack,
  sheetOptions,
  type Choice,
} from '../../shared/ui';
import {
  ANY,
  FOR_A_WHILE_MS,
  allowBlocked,
  cellOf,
  cellsBelow,
  chatName,
  clockOf,
  findNode,
  groupsOf,
  holdersOf,
  leftLong,
  lookOf,
  lower,
  nodeLink,
  patternLabel,
  patternsOf,
  typeWords,
  whereWords,
} from './permission-model';
import { parsePatterns, type PatternLine } from './pattern-input';
import { Navigator } from '../../core/navigation/navigator';

/** The selector's option that adds a pattern rather than choosing one. */
/**
 * A selector's cells are equal, so a row is as wide as its longest label times its cells. About this
 * many characters of Mono 12 (with a cell's padding) fit one row at phone width.
 */
const ROW_CHARS = 46;
const CELL_PAD = 3;

const VERBS: Record<string, string> = {
  http_read: 'read from',
  http_write: 'write to',
  mail_send: 'send mail to',
  file_write: 'write to',
};

/**
 * One node across every holder ("who may do Y?", mock 13). A tool that takes targets lists its
 * patterns as a selector (Any host is `*`, a blank cheque; the tool's own cell is what every other
 * target gets) with + Add; under the chosen one, every holder with a three-way switch and where its
 * value came from. Then Always ask (a lock: no answer can remember an allow here), the timed grants
 * on this node with End now, and Remove pattern. A secret shows its source and destinations; an MCP
 * server or a plugin its tools.
 *
 * The route is `/app/permissions/node/<node path as one segment>?target=<pattern>`: the node's id
 * (`builtin/http_read`, `mcp/portainer`, `secret/portainer-api`) URL-encoded, so `/` is `%2F`.
 */
@Component({
  selector: 'app-permission-node',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    IonContent,
    IonModal,
    NButton,
    NFact,
    NLed,
    NLedCell,
    NNote,
    NPageHeader,
    NPageBody,
    NRow,
    NSectionHead,
    NSelect,
    NSheet,
    NState,
    NSwitch3,
    NToggle,
    NTrack,
  ],
  templateUrl: './node.page.html',
  styleUrl: './node.page.scss',
  host: { class: 'ion-page' },
})
export class PermissionNodePage {
  /** From the route: the node's path. */
  readonly path = input<string>();
  /** From the query: the target pattern to show first. */
  readonly target = input<string>();

  protected readonly perms = inject(PermissionTreeService);
  private readonly conn = inject(ConnectionService);
  private readonly auth = inject(AuthService);
  private readonly chatList = inject(ChatListService);
  private readonly navigator = inject(Navigator);
  private readonly alerts = inject(AlertController);

  protected readonly online = this.conn.connected;
  protected readonly sheet = sheetOptions();
  private readonly now = signal(Date.now());

  protected readonly found = computed(() => findNode(this.perms.tree(), this.path() ?? ''));
  protected readonly node = computed(() => this.found()?.node ?? null);
  protected readonly typed = computed(() => {
    const n = this.node();
    return n?.kind === 'tool' && !!n.type;
  });
  protected readonly words = computed(() => typeWords(this.node()?.type));

  /** A pattern being added: shown as chosen until a cell is set at it, which is what stores it. */
  protected readonly draft = signal<string | null>(null);
  protected readonly adding = signal(false);
  protected readonly addText = signal('');
  /** The holder and the cell the new patterns get: the holder the page was opened for, Ask. */
  protected readonly addHolder = signal('chat');
  protected readonly addCell = signal<Cell>('ask');
  protected readonly addCells: Choice[] = [
    { value: 'allow', label: 'Allow' },
    { value: 'ask', label: 'Ask' },
    { value: 'off', label: 'Off' },
  ];
  /** The patterns a submit sent, waiting for the tree to name them. */
  protected readonly sent = signal<string[]>([]);
  /** More patterns than a wrapping selector shows well: a list, with a Remove on each row. */
  protected readonly LIST_FROM = 5;
  protected readonly asList = computed(() => {
    const n = this.node();
    return !!n && this.typed() && patternsOf(n).length >= this.LIST_FROM;
  });
  protected readonly addLines = computed<PatternLine[]>(() => {
    const n = this.node();
    return parsePatterns(this.addText(), n?.type, n ? patternsOf(n).map((p) => p.pattern ?? '') : []);
  });
  protected readonly addable = computed(() => this.addLines().filter((l) => l.status === 'ok'));
  protected readonly addHolders = computed(() => this.holders().map((h) => ({ value: h.holder, label: h.label })));
  /** The list's rows: Any, each pattern, the tool's own cell; with Chat's cell where a rule sets one. */
  protected readonly listRows = computed(() => {
    const n = this.node();
    if (!n || !this.asList()) return [];
    const now = this.now();
    return this.patterns()
      .concat([''])
      .map((p) => {
        const place = patternsOf(n).find((x) => x.pattern === p);
        const cell = place ? cellOf(place, 'chat') : undefined;
        return {
          pattern: p,
          label: patternLabel(p, n.type),
          look: place && cell ? lookOf(cell, !!place.locked, now) : null,
          removable: !!place,
        };
      });
  });
  protected lineStored(l: PatternLine): boolean {
    const n = this.node();
    return !!n && patternsOf(n).some((p) => p.pattern === l.pattern);
  }

  /** The chosen pattern; "" is the tool's own cell, null a node without patterns. */
  protected readonly selected = linkedSignal<string | null>(() => (this.typed() ? (this.target() ?? '') : null));

  protected readonly patterns = computed(() => {
    const n = this.node();
    if (!n || !this.typed()) return [];
    const have = patternsOf(n).map((p) => p.pattern ?? '');
    const draft = this.draft();
    return [...new Set([ANY, ...have, ...(draft ? [draft] : [])])];
  });

  /** The selector, cut into rows of equal cells: Any host first, the patterns, the tool's own. As
      few rows as the widest label allows, the cells spread evenly over them (3 + 3, not 2 / 1 / 3).
      Adding is the action row under it, not a cell. */
  protected readonly optionRows = computed(() => evenRows(this.selectorOptions()));
  private readonly selectorOptions = computed<Choice[]>(() => {
    const n = this.node();
    if (!n || !this.typed()) return [];
    return [
      ...this.patterns().map((p) => ({ value: p, label: patternLabel(p, n.type) })),
      { value: '', label: patternLabel('', n.type) },
    ];
  });

  /** The place shown: the node, one of its patterns, or a pattern no rule names yet. */
  protected readonly place = computed<PermissionNode | null>(() => {
    const n = this.node();
    const sel = this.selected();
    if (!n) return null;
    if (!sel) return n;
    const child = patternsOf(n).find((p) => p.pattern === sel);
    return child ?? { ...n, kind: 'target', pattern: sel, cells: cellsBelow(n), children: undefined };
  });

  /** Whether a lock covers the place from above it (a group, the tool) rather than here. */
  protected readonly lockedAbove = computed(() => {
    const f = this.found();
    if (!f) return false;
    return this.selected() ? !!f.node.locked : f.ancestors.some((a) => a.locked);
  });
  protected readonly locked = computed(() => !!this.place()?.locked);

  /** Every holder that can reach the place, by group: Built in, Agents, Widgets & watches, Devices,
      Extensions. A holder whose kind is caged and whose column names nothing here (an extension's
      code at a tool it does not use) is not listed: a cell there would decide nothing. */
  protected readonly holders = computed(() => {
    const place = this.place();
    const n = this.node();
    if (!place || !n) return [];
    const pattern = this.selected() || null;
    return holdersOf(this.perms.tree(), this.auth.devices()).flatMap((h) => {
      const c = cellOf(place, h.id);
      if (!c || c.beyond) return [];
      // A group where nothing is set decides nothing: each of its tools does. Its switch shows no key.
      const unset = n.kind === 'group' && c.origin === 'none';
      const where = unset ? 'Nothing set here: each tool decides' : whereWords(c, this.chatList.chats());
      const blocked = allowBlocked(n, pattern, h.id, this.locked() && !this.lockedAbove());
      return [
        {
          holder: h.id,
          view: h,
          label: h.label,
          sub: h.group === 'builtin' ? where : `${h.kindLabel} · ${lower(where)}`,
          cell: c,
          value: this.perms.pending(h.id, n.id, this.selected() ?? '') ?? (unset ? null : c.cell),
          unavailable: blocked ? (['allow'] as Cell[]) : [],
        },
      ];
    });
  });

  /** The segments above the list, one per group with someone in it; the count where it says more
      than the name (every group but Built in). */
  private readonly groups = computed(() => groupsOf(this.holders().map((h) => h.view)));
  protected readonly segments = computed<Choice[]>(() =>
    this.groups().map((g) => ({
      value: g.group.id,
      label: g.group.fixed ? g.group.label : `${g.group.label} ${g.holders.length}`,
    })),
  );
  /** On a phone the short words, cut into rows as the patterns' selector is. */
  protected readonly segmentRows = computed(() =>
    evenRows(
      this.groups().map((g) => ({
        value: g.group.id,
        label: g.group.fixed ? g.group.short : `${g.group.short} ${g.holders.length}`,
      })),
    ),
  );
  /** The chosen segment: Built in at first, kept while it has someone in it. */
  protected readonly segment = linkedSignal<Choice[], string>({
    source: this.segments,
    computation: (choices, prev) =>
      prev && choices.some((c) => c.value === prev.value) ? prev.value : (choices[0]?.value ?? 'builtin'),
  });
  protected readonly shown = computed(() => this.holders().filter((h) => h.view.group === this.segment()));
  /** What the chosen segment's holders are, said once under the selector. */
  protected readonly segmentAbout = computed(() => {
    const g = this.groups().find((x) => x.group.id === this.segment())?.group;
    return g && !g.fixed ? g.about : null;
  });

  /** Why Allow is not offered here, for every holder (the chat lock is said on its row). */
  protected readonly blocked = computed(() => {
    const n = this.node();
    return n ? allowBlocked(n, this.selected() || null, '', false) : null;
  });

  /** The timed grants of every chat on this node, at the tool or any of its patterns. */
  protected readonly ticks = computed(() => {
    const n = this.node();
    if (!n) return [];
    const places = [n, ...patternsOf(n)];
    const now = this.now();
    return places.flatMap((p) =>
      (cellOf(p, 'chat')?.ticks ?? []).map((t) => ({
        chat: t.chat,
        pattern: p.kind === 'target' ? (p.pattern ?? '') : '',
        title: `${p.kind === 'target' ? patternLabel(p.pattern ?? '', n.type) : n.name} · chat “${chatName(t.chat, this.chatList.chats())}”`,
        sub: `Ends ${clockOf(t.until)} · ${leftLong(t.until, now)}`,
        share: (Date.parse(t.until) - now) / FOR_A_WHILE_MS,
      })),
    );
  });

  /** The tools under a group (an MCP server, a plugin), each with Chat's cell. */
  protected readonly tools = computed(() => {
    const n = this.node();
    if (n?.kind !== 'group') return [];
    const now = this.now();
    return (n.children ?? []).map((t) => {
      const c = cellOf(t, 'chat');
      return { node: t, look: c ? lookOf(c, !!t.locked, now) : null };
    });
  });

  protected readonly heading = computed(() => {
    const p = this.selected();
    const n = this.node();
    if (!n) return '';
    if (!this.typed()) return `Who may use ${n.name}`;
    const verb = VERBS[n.name] ?? 'use it at';
    return p === null || p === '' ? `Who may ${verb} ${lower(this.words().other)}` : `Who may ${verb}`;
  });

  protected readonly kindLine = computed(() => {
    const f = this.found();
    if (!f) return '';
    const n = f.node;
    const top = n.id.split('/')[0];
    const owner = f.ancestors.at(-1);
    if (n.kind === 'secret') return n.from ? `Secret · ${n.from.split(':')[0]}` : 'Secret';
    if (n.kind === 'group') {
      const count = (n.children ?? []).length;
      const what = top === 'mcp' ? 'MCP server' : top === 'plugin' ? 'Plugin' : 'Group';
      return `${what} · ${count} ${count === 1 ? 'entry' : top === 'secret' ? 'secrets' : 'tools'}`;
    }
    const where = top === 'builtin' ? 'Built-in' : `${top === 'mcp' ? 'MCP' : 'Plugin'} · ${owner?.name ?? ''}`;
    const target = n.type
      ? `target is a ${this.words().one}`
      : top === 'builtin'
        ? 'decided by its name'
        : 'no target named';
    return `${where} · ${target}`;
  });

  /** A pattern that a rule names can be removed; Any host and the tool's own cell cannot. */
  protected readonly removable = computed(() => {
    const n = this.node();
    const sel = this.selected();
    return !!n && !!sel && patternsOf(n).some((p) => p.pattern === sel);
  });

  constructor() {
    const timer = setInterval(() => this.now.set(Date.now()), 30_000);
    inject(DestroyRef).onDestroy(() => clearInterval(timer));
    // The sheet closes once every pattern it sent is in the tree and nothing was refused.
    effect(() => {
      const n = this.node();
      const sent = this.sent();
      if (!n || !sent.length || this.perms.refusal()) return;
      const have = new Set(patternsOf(n).map((p) => p.pattern));
      if (sent.every((p) => have.has(p))) {
        this.selected.set(sent[0]);
        this.sent.set([]);
        this.adding.set(false);
      }
    });
    // A draft that a rule now names is part of the tree.
    effect(() => {
      const d = this.draft();
      const n = this.node();
      if (d && n && patternsOf(n).some((p) => p.pattern === d)) this.draft.set(null);
    });
  }

  protected choosePattern(v: string | null): void {
    this.selected.set(v ?? '');
  }

  /** + Add opens the sheet; the selection stays, so dismissing it leaves the page as it was. */
  protected startAdd(): void {
    this.addText.set('');
    this.sent.set([]);
    const hs = this.holders().map((h) => h.holder);
    this.addHolder.set(hs.includes('chat') ? 'chat' : (hs[0] ?? 'chat'));
    this.addCell.set('ask');
    this.adding.set(true);
  }

  /** One `permission.set` per pattern; the sheet stays until the tree names them all, and says a refusal. */
  protected add(): void {
    const n = this.node();
    const lines = this.addable();
    if (!n || !lines.length || !this.online()) return;
    this.sent.set(lines.map((l) => l.pattern));
    for (const l of lines) this.perms.set(this.addHolder(), n.id, l.pattern, this.addCell());
  }

  protected set(holder: string, c: Cell | null): void {
    const n = this.node();
    if (!n || !c) return;
    const lock = holder === 'chat' && this.locked() && !this.lockedAbove() && c !== 'allow';
    this.perms.set(holder, n.id, this.selected() ?? '', c, lock);
  }

  protected reset(holder: string): void {
    const n = this.node();
    if (n) this.perms.clear(holder, n.id, this.selected() ?? '');
  }

  /** Always ask: a lock on Chat's rule here, which holds Ask or Off. Turning it off keeps the cell. */
  protected lock(on: boolean): void {
    const n = this.node();
    const chat = this.holders().find((h) => h.holder === 'chat');
    if (!n || !chat) return;
    const cell: Cell = on && chat.cell.cell === 'allow' ? 'ask' : chat.cell.cell;
    this.perms.set('chat', n.id, this.selected() ?? '', cell, on);
  }

  protected endTick(chat: string, pattern: string): void {
    const n = this.node();
    if (n) this.perms.end(chat, n.id, pattern);
  }

  protected openTool(t: PermissionNode): void {
    void this.navigator.open(nodeLink(t.id).commands);
  }

  /** Remove a pattern: every rule set at it and every chat's timed grant there. Asked once. */
  protected async remove(pattern?: string): Promise<void> {
    const n = this.node();
    const sel = pattern ?? this.selected();
    const place = pattern ? (patternsOf(n!).find((p) => p.pattern === pattern) ?? null) : this.place();
    if (!n || !place || !sel) return;
    const yes = await confirmDestructive(this.alerts, {
      header: `Remove ${sel}?`,
      message: `Every rule at ${sel} goes, and so does a chat's timed grant there. A call to it then gets what ${patternLabel('', n.type).toLowerCase()} get.`,
      confirm: 'Remove',
    });
    if (!yes) return;
    for (const c of place.cells) if (c.origin === 'set') this.perms.clear(c.holder, n.id, sel);
    for (const t of cellOf(place, 'chat')?.ticks ?? []) this.perms.end(t.chat, n.id, sel);
    if (this.selected() === sel) this.selected.set('');
  }
}

/** Options cut into rows of equal cells: as many to a row as the widest label lets fit in
    `ROW_CHARS`, then spread evenly, so the rows differ by one cell at most. */
export function evenRows(options: readonly Choice[]): Choice[][] {
  if (!options.length) return [];
  const widest = Math.max(...options.map((o) => o.label.length)) + CELL_PAD;
  const perRow = Math.max(1, Math.floor(ROW_CHARS / widest));
  const rows = Math.ceil(options.length / perRow);
  const size = Math.ceil(options.length / rows);
  const out: Choice[][] = [];
  for (let i = 0; i < options.length; i += size) out.push(options.slice(i, i + size));
  return out;
}
