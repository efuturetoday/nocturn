import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  type Signal,
  computed,
  inject,
  input,
  linkedSignal,
  signal,
} from '@angular/core';
import { NgTemplateOutlet } from '@angular/common';
import { IonContent, IonFooter, IonModal, IonRefresher, IonRefresherContent } from '@ionic/angular/standalone';
import { LucideLock, LucideSearch } from '@lucide/angular';
import type { Cell } from '../../core/protocol/nocturn-protocol';
import { AuthService } from '../../core/services/auth.service';
import { ChatListService } from '../../core/services/chat-list.service';
import { ConnectionService } from '../../core/services/connection.service';
import { PermissionTreeService } from '../../core/services/permission-tree.service';
import { WorkspaceService } from '../../core/services/workspace.service';
import {
  NButton,
  NKey,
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
  NPager,
  NPane,
  NTabs,
  sheetOptions,
  type Choice,
  NSearch,
} from '../../shared/ui';
import { CellSheet, type CellTarget } from './cell-sheet';
import { type ChooserEntry, HolderChooser } from './holder-chooser';
import { PermissionMatrix } from './matrix';
import {
  ANY,
  type CellLook,
  type Filter,
  type HolderView,
  type TreeRow,
  chatName,
  columnOf,
  groupsOf,
  holderName,
  holdersOf,
  lookFor,
  nodeLink,
  rowCellOf,
  summary,
  whereWords,
} from './permission-model';
import { Navigator } from '../../core/navigation/navigator';

interface HolderPane {
  label: Signal<string>;
  column: Signal<ReturnType<typeof columnOf> | null>;
  sentence: Signal<string>;
  asks: Signal<readonly string[]>;
}

const FILTERS: Choice<Filter>[] = [
  { value: 'all', label: 'All' },
  { value: 'changed', label: 'Changed' },
  { value: 'timed', label: 'Timed' },
  { value: 'allowed', label: 'Allowed' },
];

/** The third tab's value while no other holder is chosen: its pane lists them to choose from. */
const OTHERS = '…others';

/** How often the time left on a timed grant is redrawn. */
const TICK_MS = 30_000;

/**
 * The permission tree read by holder ("what may X do?", mock 12).
 *
 * On a phone: tabs for Chat and Voice, the owner's own surfaces, then one whose value is any other
 * holder, chosen in a sheet grouped by kind (Agents, Widgets & watches, Devices, Extensions); a pager
 * of their columns, swiped between (`n-pager`). In each column, one sentence that sums it, a filter,
 * then the tree as sections (Built-in tools, one per MCP server and plugin, Secrets), every row ending
 * in its cell. Tapping a row opens the node across every holder ("who may do Y?", the node page);
 * tapping the cell opens a sheet that sets it for this holder.
 *
 * From `md` up the matrix (Ionic's display classes switch the two): every place a line; Chat, Voice
 * and the holders compared beside them (pinned, up to three, kept on this device) as columns; then
 * one column per group of holders whose cell sums the group ("■ ALLOW · 2") and opens a sheet of who
 * allows and asks. A group's head unfolds it into its holders' columns, one group at a time, which
 * scroll sideways by themselves while the place column and the rest stay.
 */
@Component({
  selector: 'app-permission-tree',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    NSearch,
    IonContent,
    IonFooter,
    IonModal,
    IonRefresher,
    IonRefresherContent,
    LucideLock,
    LucideSearch,
    NButton,
    NKey,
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
    NPager,
    NPane,
    NTabs,
    NgTemplateOutlet,
    CellSheet,
    HolderChooser,
    PermissionMatrix,
  ],
  templateUrl: './tree.page.html',
  styleUrl: './tree.page.scss',
  host: { class: 'ion-page' },
})
export class PermissionTreePage {
  /** From the query: the holder to show first (`?holder=agent:backup`). */
  readonly holder = input<string>();

  protected readonly perms = inject(PermissionTreeService);
  private readonly conn = inject(ConnectionService);
  private readonly workspaces = inject(WorkspaceService);
  private readonly auth = inject(AuthService);
  private readonly chatList = inject(ChatListService);
  private readonly navigator = inject(Navigator);

  protected readonly filters = FILTERS;
  protected readonly others = OTHERS;
  /** From md the matrix is the page's one pane. */
  protected readonly wideTab: Choice[] = [{ value: 'all', label: 'Every holder' }];
  protected readonly sheet = sheetOptions();
  protected readonly ws = this.workspaces.activeTitle;
  protected readonly online = this.conn.connected;

  protected readonly filter = signal<string | null>('all');
  protected readonly searching = signal(false);
  protected readonly query = signal('');
  /** The holder whose column shows the places it has nothing at, too. */
  protected readonly showAllFor = signal<string | null>(null);
  protected readonly editing = signal<CellTarget | null>(null);
  protected readonly now = signal(Date.now());
  protected readonly filterValue = computed(() => (this.filter() ?? 'all') as Filter);

  protected readonly holders = computed(() => holdersOf(this.perms.tree(), this.auth.devices()));
  private readonly byId = computed(() => new Map(this.holders().map((h) => [h.id, h])));

  // ── phone: Chat, Voice, and one other holder ────────────────────────────────

  /** Chat and Voice: the tabs of their own. Before the tree is there, by name. */
  private builtin(id: string): boolean {
    const h = this.byId().get(id);
    return h ? h.group === 'builtin' : id === 'chat' || id === 'voice';
  }

  protected readonly selected = linkedSignal(() => this.holder() ?? 'chat');
  /** The other holder the third tab shows: the last one chosen, kept while Chat or Voice is shown. */
  protected readonly other = linkedSignal<string | null>(() => {
    const h = this.holder();
    return h && !this.builtin(h) ? h : null;
  });
  protected readonly choosing = signal(false);

  protected readonly chatNamed = (id: string): string => `“${chatName(id, this.chatList.chats())}”`;

  private label(id: string): string {
    return this.byId().get(id)?.label ?? holderName(id);
  }

  private waiting(h: HolderView): number {
    return h.kind === 'agent' ? (this.perms.pendingByAgent().get(holderName(h.id))?.length ?? 0) : 0;
  }

  protected readonly tabs = computed<Choice[]>(() => {
    const own: Choice[] = this.holders()
      .filter((h) => h.group === 'builtin')
      .map((h) => ({ value: h.id, label: h.label, sub: h.cap }));
    const rest = this.holders().filter((h) => h.group !== 'builtin');
    const o = this.other();
    if (!rest.length && !o) return own;
    const chosen = o ? this.byId().get(o) : undefined;
    const third: Choice = chosen
      ? { value: chosen.id, label: chosen.label, ident: chosen.ident, sub: chosen.cap, menu: true }
      : { value: OTHERS, label: 'Others', sub: `${rest.length} more`, menu: true };
    const waiting = rest.reduce((n, h) => n + this.waiting(h), 0);
    return [...own, waiting ? { ...third, count: waiting, countAsk: true } : third];
  });

  /** The pager's panes: as the tabs, or the chosen holder's alone while the tree is on its way. */
  protected readonly paneTabs = computed<Choice[]>(() => {
    const tabs = this.tabs();
    if (tabs.length) return tabs;
    const h = this.selected();
    return [{ value: h, label: this.label(h) }];
  });

  /** The other holders by group, each with what its column holds, for the chooser. */
  protected readonly chooser = computed(() => {
    const tree = this.perms.tree();
    if (!tree) return [];
    const now = this.now();
    return groupsOf(this.holders())
      .filter((g) => !g.group.fixed)
      .map((g) => ({
        group: g.group,
        entries: g.holders.map((h): ChooserEntry => {
          const c = columnOf(tree, h.id, { now }).counts;
          const held = [c.allow && `${c.allow} allow`, c.ask && `${c.ask} ask`].filter(Boolean) as string[];
          return {
            holder: h,
            sub: [h.cap, ...(held.length ? held : ['nothing yet'])].join(' · '),
            waiting: this.waiting(h),
          };
        }),
      }));
  });

  private readonly holderPanes = new Map<string, HolderPane>();

  /** One holder's pane: its column, the sentence that sums it and what it asks for, each computed once. */
  protected paneOf(h: string): HolderPane {
    let pane = this.holderPanes.get(h);
    if (!pane) {
      pane = this.holderPane(h);
      this.holderPanes.set(h, pane);
    }
    return pane;
  }

  private holderPane(h: string): HolderPane {
    const label = computed(() => this.label(h));
    const column = computed(() => {
      const tree = this.perms.tree();
      if (!tree) return null;
      return columnOf(tree, h, {
        filter: (this.filter() ?? 'all') as Filter,
        query: this.query(),
        showAll: this.showAllFor() === h || !!this.query(),
        now: this.now(),
        chat: this.chatNamed,
      });
    });
    const sentence = computed(() => {
      const c = column();
      return c ? summary(label(), c.counts) : '';
    });
    /** The tools an agent asked for and does not have. */
    const asks = computed(() =>
      this.byId().get(h)?.kind === 'agent' ? (this.perms.pendingByAgent().get(holderName(h)) ?? []) : [],
    );
    return { label, column, sentence, asks };
  }

  protected pick(h: string | null): void {
    if (!h || h === this.selected()) return;
    if (h !== OTHERS && !this.builtin(h)) this.other.set(h);
    this.selected.set(h);
    this.showAllFor.set(null);
  }

  /** The third tab pressed while it is shown: choose another holder. */
  protected again(h: string): void {
    if (h === OTHERS || !this.builtin(h)) this.choosing.set(true);
  }

  protected chooseOther(h: string): void {
    this.choosing.set(false);
    this.other.set(h);
    this.selected.set(h);
    this.showAllFor.set(null);
  }

  protected readonly loading = computed(
    () => !this.perms.tree() && (this.perms.loading() || this.conn.state() !== 'connected'),
  );

  constructor() {
    const timer = setInterval(() => this.now.set(Date.now()), TICK_MS);
    inject(DestroyRef).onDestroy(() => clearInterval(timer));
  }

  protected toggleSearch(): void {
    this.searching.update((v) => !v);
    if (!this.searching()) this.query.set('');
  }

  // ── both ─────────────────────────────────────────────────────────────────────

  /** A row's cell for this holder, or the cell the owner just chose while the tree catches up. */
  protected lookAt(r: TreeRow, holder: string): CellLook {
    return lookFor(r, holder, this.now(), this.perms.pending(holder, r.node.id, r.pattern ?? ''));
  }

  protected open(r: TreeRow): void {
    const link = nodeLink(r.node.id, r.pattern ?? undefined);
    void this.navigator.open(link.commands, { queryParams: link.queryParams });
  }

  protected openGroup(id: string): void {
    void this.navigator.open(nodeLink(id).commands);
  }

  protected review(h: string): void {
    void this.navigator.open(['/app/permissions/request', h]);
  }

  protected edit(r: TreeRow, holder: string, ev?: Event): void {
    ev?.stopPropagation();
    const cell = rowCellOf(r, holder);
    if (!cell || cell.beyond) return;
    this.perms.dismissNotes();
    this.editing.set({
      holder,
      holderLabel: this.label(holder),
      node: r.node,
      pattern: r.pattern,
      cell,
      where: whereWords(cell, this.chatList.chats()),
      locked: r.locked,
    });
  }

  /** Set the cell. Where Chat's lock sits here, the lock stays: a lock holds Ask or Off. */
  protected choose(c: Cell): void {
    const e = this.editing();
    if (!e) return;
    const lock = e.locked && e.holder === 'chat' && c !== 'allow';
    this.perms.set(e.holder, e.node.id, e.pattern ?? '', c, lock);
    this.editing.set(null);
  }

  protected reset(): void {
    const e = this.editing();
    if (!e) return;
    this.perms.clear(e.holder, e.node.id, e.pattern ?? '');
    this.editing.set(null);
  }

  protected allowAny(): void {
    const e = this.editing();
    if (!e) return;
    this.perms.set(e.holder, e.node.id, ANY, 'allow');
    this.editing.set(null);
  }

  protected openEditing(): void {
    const e = this.editing();
    this.editing.set(null);
    if (!e) return;
    const link = nodeLink(e.node.id, e.pattern ?? undefined);
    void this.navigator.open(link.commands, { queryParams: link.queryParams });
  }

  protected pull(ev: Event): void {
    this.perms.refresh();
    void (ev as CustomEvent & { target: { complete(): Promise<void> } }).target.complete();
  }
}
