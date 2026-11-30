import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import {
  ActionSheetController,
  IonContent,
  IonModal,
  IonRefresher,
  IonRefresherContent,
} from '@ionic/angular/standalone';
import { LucideSearch } from '@lucide/angular';
import { AccountsService } from '../../core/services/accounts.service';
import { ConnectionService } from '../../core/services/connection.service';
import { LibraryService } from '../../core/services/library.service';
import { McpService } from '../../core/services/mcp.service';
import { PluginService } from '../../core/services/plugin.service';
import { SkillService } from '../../core/services/skill.service';
import { WorkspaceService } from '../../core/services/workspace.service';
import {
  NButton,
  NKey,
  NLedCell,
  NPageHeader,
  NPageBody,
  NPager,
  NPane,
  NPlus,
  NRow,
  NSearch,
  NSectionHead,
  NSelect,
  NSheet,
  NState,
  NStrip,
  NTabs,
  sheetOptions,
  type Choice,
} from '../../shared/ui';
import { AddMcpForm } from './add-mcp-form';
import { BuiltInExtensions, type BuiltInRow } from './built-in/built-in';
import { LibraryHome } from './library-home';
import {
  cellOf,
  installedSub,
  KIND_ORDER,
  KINDS,
  kindWord,
  matches,
  mergeInstalled,
  needOf,
  signInFrom,
  type SignInFrom,
  passes,
  type Installed,
  type KindFilter,
} from './extensions.model';
import { Navigator } from '../../core/navigation/navigator';

/** The kind filter, as the Library's: everything, then each kind by its plural. */
const FILTERS: Choice[] = [
  { value: 'all', label: 'All' },
  ...KIND_ORDER.map((k) => ({ value: k, label: KINDS[k].plural })),
];

/**
 * Extensions (mock 17): what the workspace is extended with, as one list with a kind, and the Library
 * it is installed from as the second segment. A row says its state, or the one thing it needs. The
 * Library is a shop (`app-library-home`): its own search, shelves and cards; the header's search key
 * is the Installed list's.
 *
 * The header's Add key asks what to add: an MCP server by its address (the sheet the Installed list's
 * last row opens too), or something from the Library.
 */
@Component({
  selector: 'app-extensions',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    NSearch,
    IonContent,
    IonModal,
    IonRefresher,
    IonRefresherContent,
    NPlus,
    LucideSearch,
    NButton,
    NKey,
    NLedCell,
    NPageHeader,
    NPageBody,
    NRow,
    NSectionHead,
    NSelect,
    NSheet,
    NState,
    NStrip,
    NTabs,
    NPager,
    NPane,
    AddMcpForm,
    LibraryHome,
  ],
  templateUrl: './extensions.page.html',
  styleUrl: './extensions.page.scss',
  host: { class: 'ion-page' },
})
export class ExtensionsPage {
  protected readonly library = inject(LibraryService);
  protected readonly mcp = inject(McpService);
  protected readonly accounts = inject(AccountsService);
  private readonly skills = inject(SkillService);
  private readonly plugins = inject(PluginService);
  private readonly conn = inject(ConnectionService);
  private readonly workspaces = inject(WorkspaceService);
  private readonly navigator = inject(Navigator);
  private readonly sheets = inject(ActionSheetController);
  private readonly builtIn = inject(BuiltInExtensions);

  protected readonly filters = FILTERS;
  protected readonly sheet = sheetOptions();
  protected readonly segment = signal<string | null>('installed');
  protected readonly filter = signal<string | null>('all');
  protected readonly searching = signal(false);
  protected readonly query = signal('');
  protected readonly adding = signal(false);

  protected readonly ws = this.workspaces.activeTitle;
  protected readonly online = this.conn.connected;
  protected readonly waiting = computed(() => !this.conn.connected() && this.conn.state() !== 'disconnected');

  protected readonly installed = computed(() =>
    mergeInstalled(this.skills.skills(), this.plugins.plugins(), this.mcp.servers(), this.library.catalog()),
  );

  protected readonly installedRows = computed(() =>
    this.installed()
      .filter((i) => passes(i.kinds, this.kind()) && matches(this.query(), i.id, i.title, i.skill?.description))
      .map((i) => {
        const from = this.signInFrom(i.id);
        return { item: i, kind: kindWord(i.kinds), sub: installedSub(i), cell: cellOf(i, from), need: needOf(i, from) };
      }),
  );

  /** SSH, Mail and the secret-source providers, each with its connections: shown under all kinds. */
  protected readonly builtInRows = computed(() =>
    this.kind() === 'all' ? this.builtIn.rows().filter((b) => matches(this.query(), b.title, b.sub)) : [],
  );

  protected readonly tabs = computed<Choice[]>(() => [
    { value: 'installed', label: 'Installed', count: this.installed().length || '' },
    { value: 'library', label: 'Library' },
  ]);

  /** Nothing has arrived yet: the connection is coming up and the lists are still empty. */
  protected readonly loading = computed(
    () => !this.conn.connected() && this.installed().length === 0 && this.waiting(),
  );

  constructor() {
    // Asked for here rather than on connect: a daemon without a catalog answers with an error.
    this.library.list();
  }

  protected kind(): KindFilter {
    return (this.filter() ?? 'all') as KindFilter;
  }

  /** The header's Add: an MCP server by address, or the Library to install from. */
  protected async add(): Promise<void> {
    const sheet = await this.sheets.create({
      cssClass: 'n-overlay',
      buttons: [
        { text: 'MCP server by address', handler: () => this.adding.set(true) },
        { text: 'Browse the library', handler: () => this.segment.set('library') },
        { text: 'Cancel', role: 'cancel' },
      ],
    });
    await sheet.present();
  }

  protected toggleSearch(): void {
    this.searching.update((v) => !v);
    if (!this.searching()) this.query.set('');
  }

  protected openBuiltIn(b: BuiltInRow): void {
    void this.navigator.open(['/app/extensions/built-in', ...b.path]);
  }

  protected open(id: string): void {
    void this.navigator.open(['/app/extensions', id]);
  }

  protected act(item: Installed, ev: Event): void {
    ev.stopPropagation();
    // A sign-in's outcome comes back on its own: the daemon reloads once the token is stored.
    if (needOf(item, this.signInFrom(item.id)) === 'sign-in') this.accounts.connect(item.id);
    else this.mcp.reload();
  }

  /** Where a server's sign-in can finish: a browser cannot, so its rows offer no key. */
  private signInFrom(server: string): SignInFrom {
    const ready = this.accounts.loaded();
    return signInFrom(server, this.accounts.inApp, ready ? this.accounts.accounts().map((a) => a.server) : null);
  }

  protected retry(): void {
    this.library.refresh();
  }

  protected pull(ev: Event): void {
    this.library.refresh();
    void (ev as CustomEvent & { target: { complete(): Promise<void> } }).target.complete();
  }
}
