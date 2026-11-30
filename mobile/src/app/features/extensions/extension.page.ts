import { ChangeDetectionStrategy, Component, computed, DestroyRef, effect, inject, input, signal } from '@angular/core';
import { AlertController, IonContent, NavController } from '@ionic/angular/standalone';
import { AccountsService } from '../../core/services/accounts.service';
import { ChatListService } from '../../core/services/chat-list.service';
import { ConnectionService } from '../../core/services/connection.service';
import { LibraryService } from '../../core/services/library.service';
import { McpService } from '../../core/services/mcp.service';
import { PermissionTreeService } from '../../core/services/permission-tree.service';
import { PluginService } from '../../core/services/plugin.service';
import { SkillService } from '../../core/services/skill.service';
import { WorkspaceService } from '../../core/services/workspace.service';
import { MarkdownComponent } from '../../shared/markdown';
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
  NState,
  NToggle,
} from '../../shared/ui';
import type { CellVariant, Signal } from '../../shared/ui';
import {
  carriesWords,
  entryKinds,
  frontmatterName,
  hostOf,
  installedFor,
  leftToDo,
  mergeInstalled,
  signInFrom,
  sizeWord,
  standingOf,
  stripFrontmatter,
  toolGroups,
  treeTools,
  type Installed,
  type Need,
} from './extensions.model';
import { chatName, nodeLink } from '../permissions/permission-model';
import { PluginSettingsSection } from './plugin-settings';
import { Credential } from '../../shared/secrets';
import { TemplateRequestsSection } from './template-requests';
import { LibraryProduct } from './library-product';
import { Navigator } from '../../core/navigation/navigator';

/** How often a timed cell's time left is read again. */
const TICK_MS = 30_000;

/** One tool as the page lists it: its name as the tree has it, Chat's cell, and the node it opens. */
interface ToolLine {
  key: string;
  name: string;
  sub?: string;
  /** A note under the row in ink ("no target named · blank cheque"). */
  warn?: string;
  cell: { state: Signal; word: string; variant: CellVariant; detail?: string };
  /** The tool's node in the permission tree; absent before it is installed. */
  node?: string;
}

/**
 * One extension (mock 18), installed or still in the Library. Installed, the page answers three
 * things: whether it works (the header's readout, the server's address and account, what is left to
 * do), what it can do and what it is allowed (every tool as a row with Chat's cell, from the
 * permission tree), and what it is (its instructions, its settings); Remove, behind one confirmation,
 * stands at the foot. Still in the Library, it is the entry's product page (`app-library-product`),
 * with Install at the foot.
 */
@Component({
  selector: 'app-extension',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    IonContent,
    LibraryProduct,
    MarkdownComponent,
    Credential,
    PluginSettingsSection,
    TemplateRequestsSection,
    NButton,
    NFact,
    NLed,
    NLedCell,
    NNote,
    NPageHeader,
    NPageBody,
    NRow,
    NSectionHead,
    NState,
    NToggle,
  ],
  templateUrl: './extension.page.html',
  styleUrl: './extension.page.scss',
  host: { class: 'ion-page' },
})
export class ExtensionPage {
  /** From the route. */
  readonly id = input<string>();

  protected readonly library = inject(LibraryService);
  protected readonly accounts = inject(AccountsService);
  protected readonly perms = inject(PermissionTreeService);
  private readonly mcp = inject(McpService);
  private readonly plugins = inject(PluginService);
  private readonly skills = inject(SkillService);
  private readonly chatList = inject(ChatListService);
  private readonly conn = inject(ConnectionService);
  private readonly workspaces = inject(WorkspaceService);
  private readonly alerts = inject(AlertController);
  private readonly nav = inject(NavController);
  private readonly navigator = inject(Navigator);

  protected readonly ws = this.workspaces.activeTitle;
  protected readonly online = this.conn.connected;
  protected readonly reading = signal(false);
  private readonly now = signal(Date.now());

  /** The catalog's entry for this id, if it has one. */
  protected readonly entry = computed(() => this.library.catalog()?.entries.find((e) => e.id === this.id()));

  private readonly all = computed(() =>
    mergeInstalled(this.skills.skills(), this.plugins.plugins(), this.mcp.servers(), this.library.catalog()),
  );

  /** The installed extension: by its folder, or the one the catalog entry became. */
  protected readonly item = computed<Installed | undefined>(() => {
    const e = this.entry();
    return this.all().find((i) => i.id === this.id()) ?? (e ? installedFor(e, this.all()) : undefined);
  });

  /** The catalog's entry while it is not installed: the page is then its product page
      (`app-library-product`), its Install key at the foot. */
  protected readonly product = computed(() => (this.item() ? undefined : this.entry()));
  /** The shelf it stands on, by the catalog's name for it. */
  protected readonly shelf = computed(() => {
    const id = this.entry()?.category;
    return this.library.catalog()?.categories?.find((c) => c.id === id)?.label;
  });

  protected readonly title = computed(() => this.item()?.title ?? this.entry()?.title ?? this.id() ?? '');
  protected readonly kinds = computed(() => {
    const i = this.item();
    const e = this.entry();
    return i?.kinds.length ? i.kinds : e ? entryKinds(e) : [];
  });
  /** What it is; an installed one then says how it stands, behind its LED (the readout). */
  protected readonly sub = computed(() => carriesWords(this.kinds()) + (this.item() ? '' : ' · catalog'));
  protected readonly standing = computed(() => {
    const i = this.item();
    return i ? standingOf(i) : null;
  });
  protected readonly description = computed(() => this.entry()?.description || this.item()?.skill?.description || '');

  // ── whether it works ──────────────────────────────────────────────────────

  /** The address it dials, said once. */
  protected readonly serverUrl = computed(() => this.item()?.server?.url ?? this.entry()?.url);
  /** The account this server signs in with, when it has one: whether a token is held for it. */
  protected readonly account = computed(() => {
    const i = this.item();
    return i?.server ? this.accounts.accounts().find((a) => a.server === i.id) : undefined;
  });
  /** Where this server's sign-in can finish (the app, or a browser that cannot receive it). */
  private readonly signIn = computed(() => {
    const ready = this.accounts.loaded();
    return signInFrom(
      this.id() ?? '',
      this.accounts.inApp,
      ready ? this.accounts.accounts().map((a) => a.server) : null,
    );
  });
  protected readonly todo = computed(() => {
    const i = this.item();
    return i ? leftToDo(i, this.signIn()) : [];
  });

  /** The host the server's token goes to, the one a secret given it must name. */
  protected readonly serverHosts = computed(() => {
    const url = this.item()?.server?.url;
    if (!url) return [];
    try {
      return [new URL(url).host.toLowerCase()];
    } catch {
      return [];
    }
  });
  /** How a server that takes a token has it: the secret it points at, one kept in its shard, or none
      yet (and whether the one it points at cannot be used for it). */
  protected readonly token = computed(() => {
    const i = this.item();
    const s = i?.server;
    if (!i || !s || (s.auth !== 'token' && s.auth !== 'secret')) return null;
    const current = s.auth === 'secret' ? s.secret : undefined;
    return {
      consumer: i.id,
      title: i.title,
      current,
      set: !s.needsCredential,
      unusable: !!s.needsCredential && !!current,
    };
  });
  /** The token's sheet: its fact's key opens it, and so does the row under Left to do. */
  protected readonly tokenOpen = signal(false);

  // ── what it can do, and what it is allowed ────────────────────────────────

  protected readonly hasTools = computed(() => this.kinds().includes('plugin') || this.kinds().includes('mcp'));

  /**
   * The installed extension's tools, each with Chat's cell, as the permission tree has them, each
   * opening its node. Null while there is nothing to list: a server not connected has listed none, a
   * tree on its way. (Before it is installed the page is the product page, which lists them itself.)
   */
  protected readonly tools = computed<ToolLine[] | null>(() => {
    const i = this.item();
    const tree = this.perms.tree();
    const rows = i && tree ? treeTools(tree, i, this.now(), this.chatNamed) : null;
    return rows
      ? rows.map((r) => ({
          key: r.key,
          name: r.name,
          sub: r.sub || undefined,
          warn: r.warn,
          cell: r.look,
          node: r.node.id,
        }))
      : null;
  });
  /** How many tools, for the section's head: those listed, else what the daemon counted. */
  protected readonly toolCount = computed(() => {
    const listed = this.tools()?.length;
    const i = this.item();
    return listed ?? i?.plugin?.tools ?? (i?.server?.state === 'connected' ? i.server.tools : undefined);
  });
  /** Why an installed extension's tools are not listed: the tree is not here, or has none of them. */
  protected readonly toolsWhy = computed(() => {
    const i = this.item();
    if (this.tools()) return null;
    if (!i) return 'The catalog does not list its tools; they are known once it is installed.';
    if (this.perms.error()) return 'error';
    if (!this.perms.tree()) return 'loading';
    switch (i.server?.state) {
      case 'needs auth':
        return 'Its tools are listed once you sign in.';
      case 'connecting':
        return 'Its tools are listed once it has connected.';
      case 'failed':
        return 'Its tools are listed once it connects.';
    }
    return 'It brings no tools.';
  });
  /** The group of the tree that holds every holder's cells at its tools. */
  private readonly treeGroup = computed(() => {
    const i = this.item();
    return i ? toolGroups(i)[0] : undefined;
  });

  // ── its instructions ──────────────────────────────────────────────────────

  protected readonly hasSkill = computed(() => this.kinds().includes('skill'));
  protected readonly skillName = computed(() => this.item()?.skill?.name);
  /** "Instructions for the assistant · 1.8 KB": the file's size as installed, or as the catalog has it. */
  protected readonly skillNote = computed(() => {
    const bytes = this.item()?.skill?.bytes ?? this.entry()?.skill?.length;
    return bytes ? `Instructions for the assistant · ${sizeWord(bytes)}` : 'Instructions for the assistant';
  });
  /** The skill's own name, where it is not the page's: `gmail` beside the plugin Gmail (read-only). */
  protected readonly skillIdent = computed(() => {
    const skill = this.entry()?.skill;
    const name = this.skillName() ?? (skill ? frontmatterName(skill) : null);
    return name && name !== this.title() ? name : undefined;
  });

  /** The skill as written, without its preamble. The installed one is read from the daemon. */
  protected readonly skillText = computed(() => {
    const name = this.skillName();
    const raw = name ? this.skills.bodies()[name] : this.entry()?.skill;
    return raw === undefined ? null : stripFrontmatter(raw);
  });

  protected readonly switchable = computed(() => {
    const s = this.item()?.skill;
    return !!s && !s.partOf;
  });

  protected readonly installing = computed(() => this.library.installing() === this.id());
  protected readonly missing = computed(() => !this.item() && !this.entry());

  private readonly chatNamed = (id: string): string => `“${chatName(id, this.chatList.chats())}”`;

  constructor() {
    // A page opened by a link (the tree, a chat) comes before the list page has asked for the catalog,
    // which holds its title, description and tools; the daemon serves it from its cache.
    this.library.list();
    // The installed skill's text comes from the daemon, and a list broadcast clears what was read.
    effect(() => {
      const name = this.skillName();
      if (this.reading() && name) this.skills.read(name);
    });
    const timer = setInterval(() => this.now.set(Date.now()), TICK_MS);
    inject(DestroyRef).onDestroy(() => clearInterval(timer));
  }

  protected install(): void {
    const id = this.id();
    if (id) this.library.install(id);
  }

  /** The key of a thing left to do. A sign-in's outcome comes back on its own: the daemon reloads
      the workspace once the token is stored and sends the servers as they then stand. */
  protected act(need: Need): void {
    const i = this.item();
    if (!i) return;
    if (need === 'sign-in') this.accounts.connect(i.id);
    else if (need === 'credential') this.tokenOpen.set(true);
    else this.mcp.reload();
  }

  protected retry(): void {
    this.library.refresh();
  }

  protected readSkill(): void {
    const name = this.skillName();
    if (name) this.skills.read(name);
    this.reading.update((v) => !v);
  }

  protected setOn(on: boolean): void {
    const s = this.item()?.skill;
    if (s && s.enabled !== on) this.skills.enable(s.name, on);
  }

  /** A tool's node: who may use it, across every holder. */
  protected openTool(node: string): void {
    void this.navigator.open(nodeLink(node).commands);
  }

  /** The extension's group in the tree: every holder's cells at its tools and at the server itself. */
  protected openTree(): void {
    const group = this.treeGroup();
    void this.navigator.open(group ? nodeLink(group).commands : ['/app/permissions']);
  }

  /**
   * One confirmation that says what goes with it. One folder, one removal: the account stored for it
   * and the remembered permission to reach its hosts go with it, which is the part nobody would guess.
   */
  protected async remove(): Promise<void> {
    const i = this.item();
    if (!i) return;
    const hosts = [i.entry?.hosts?.join(', '), i.server ? hostOf(i.server.url) : ''].filter(Boolean).join(', ');
    const skillOnly = !!i.skill && !i.server && !i.plugin;
    const parts: string[] = [];
    if (i.server) parts.push('Its declaration and any token stored for it are deleted.');
    if (i.plugin) parts.push('Its folder is deleted, and any account connected for it goes with it.');
    if (skillOnly) parts.push('Its folder is deleted; there is no trash for skills.');
    if (hosts) {
      parts.push(
        `The remembered permission to reach ${hosts} is revoked too; if you had allowed it for something else, Nocturn will ask once more.`,
      );
    }
    parts.push(
      skillOnly
        ? 'You can install it again from the Library; to keep it without the assistant seeing it, switch it off instead.'
        : 'You can install it again from the Library.',
    );
    const yes = await confirmDestructive(this.alerts, {
      header: `Remove ${i.title}?`,
      message: parts.join(' '),
      confirm: 'Remove',
    });
    if (yes) this.doRemove(i);
  }

  private doRemove(i: Installed): void {
    if (i.server) this.mcp.remove(i.id);
    if (i.plugin) this.plugins.remove(i.id);
    if (i.skill && !i.server && !i.plugin) this.skills.remove(i.skill.name);
    if (!this.entry()) void this.nav.navigateBack('/app/extensions');
  }
}
