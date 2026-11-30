import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { AlertController, IonContent, NavController } from '@ionic/angular/standalone';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type {
  Account,
  LibraryCatalog,
  MCPServer,
  PermissionCell,
  PermissionNode,
  PermissionTree,
  Skill,
} from '../../core/protocol/nocturn-protocol';
import { Navigator } from '../../core/navigation/navigator';
import { AccountsService } from '../../core/services/accounts.service';
import { ChatListService } from '../../core/services/chat-list.service';
import { ConnectionService } from '../../core/services/connection.service';
import { LibraryService } from '../../core/services/library.service';
import { McpService } from '../../core/services/mcp.service';
import { PermissionTreeService } from '../../core/services/permission-tree.service';
import { PluginService } from '../../core/services/plugin.service';
import { SkillService } from '../../core/services/skill.service';
import { WidgetService } from '../../core/services/widget.service';
import { WorkspaceService } from '../../core/services/workspace.service';
import { ExtensionPage } from './extension.page';

const CATALOG: LibraryCatalog = {
  type: 'library.catalog',
  version: '1',
  entries: [
    {
      id: 'notion',
      title: 'Notion',
      description: 'Search and edit Notion pages and databases.',
      carries: ['mcp'],
      url: 'https://mcp.notion.com/mcp',
    },
    {
      id: 'gmail',
      title: 'Gmail (read-only)',
      description: 'Search and read your mail.',
      carries: ['plugin', 'skill'],
      tools: ['gmail_search', 'gmail_read'],
      uses: ['http_read'],
      hosts: ['gmail.googleapis.com'],
      skill: '---\nname: gmail\ndescription: How to read mail.\n---\n\n# Gmail\n',
    },
  ],
};

const cellAt = (holder: string, cell: PermissionCell['cell'], origin: PermissionCell['origin']): PermissionCell => ({
  holder,
  cell,
  origin,
  where: '',
});
const toolNode = (name: string, cell: PermissionCell['cell'], origin: PermissionCell['origin']): PermissionNode => ({
  id: `mcp/notion/${name}`,
  name,
  kind: 'tool',
  cells: [cellAt('chat', cell, origin), cellAt('voice', 'off', 'default')],
});
const TREE: PermissionTree = {
  holders: [
    { id: 'chat', kind: 'chat' },
    { id: 'voice', kind: 'voice' },
  ],
  nodes: [
    {
      id: 'mcp',
      name: 'mcp',
      kind: 'group',
      cells: [],
      children: [
        {
          id: 'mcp/notion',
          name: 'notion',
          kind: 'group',
          cells: [cellAt('chat', 'ask', 'default'), cellAt('voice', 'off', 'default')],
          children: [
            toolNode('create_page', 'ask', 'default'),
            toolNode('search', 'allow', 'default'),
            toolNode('delete_page', 'off', 'set'),
          ],
        },
      ],
    },
  ],
};

const RAW = 'mcp: connect notion: credential injection: secret "ext:notion@mcp.notion.com/oauth": secret not found';

const servers = signal<MCPServer[]>([]);
const skills = signal<Skill[]>([]);
const tree = signal<PermissionTree | null>(null);
const navigator = { open: vi.fn(() => Promise.resolve(true)) };
const accounts = {
  inApp: true,
  loaded: signal(true),
  accounts: signal<Account[]>([{ server: 'notion', connected: false }]),
  busy: signal(false),
  connecting: signal<string | null>(null),
  connect: vi.fn(),
};
const mcp = { servers, reload: vi.fn(), remove: vi.fn() };

beforeEach(() => {
  servers.set([]);
  skills.set([]);
  tree.set(TREE);
  navigator.open.mockClear();
  accounts.accounts.set([{ server: 'notion', connected: false }]);
  accounts.inApp = true;
  accounts.connect.mockClear();
  mcp.reload.mockClear();
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: AccountsService, useValue: accounts },
      { provide: McpService, useValue: mcp },
      {
        provide: LibraryService,
        useValue: {
          catalog: signal(CATALOG),
          unavailable: signal(null),
          loading: signal(false),
          installing: signal(null),
          list: vi.fn(),
        },
      },
      { provide: PluginService, useValue: { plugins: signal([]) } },
      { provide: SkillService, useValue: { skills, bodies: signal({}), read: vi.fn() } },
      {
        provide: PermissionTreeService,
        useValue: { tree, error: signal(null), loading: signal(false), refresh: vi.fn() },
      },
      { provide: ChatListService, useValue: { chats: signal([]) } },
      { provide: Navigator, useValue: navigator },
      {
        provide: ConnectionService,
        useValue: { connected: signal(true), state: signal('connected'), currentUrl: signal('ws://homelab:8788/ws') },
      },
      { provide: WorkspaceService, useValue: { activeTitle: signal('Main') } },
      { provide: WidgetService, useValue: { templates: signal([]), acceptTemplate: vi.fn(), revokeTemplate: vi.fn() } },
      { provide: AlertController, useValue: {} },
      { provide: NavController, useValue: {} },
    ],
  });
  // Ionic's content needs a browser's layout; the page's own markup is what is under test.
  TestBed.overrideComponent(ExtensionPage, { remove: { imports: [IonContent] } });
});

function render(server: MCPServer | null, id = 'notion') {
  servers.set(server ? [server] : []);
  const f = TestBed.createComponent(ExtensionPage);
  f.componentRef.setInput('id', id);
  f.detectChanges();
  const el = f.nativeElement as HTMLElement;
  const text = () => el.textContent!.replace(/\s+/g, ' ');
  const key = (label: string) =>
    [...el.querySelectorAll('button')].find((b) => b.textContent!.trim().toLowerCase() === label.toLowerCase());
  const rows = () => [...el.querySelectorAll('n-row')] as HTMLElement[];
  const row = (name: string) => rows().find((r) => r.querySelector('.name')?.textContent?.trim() === name);
  const head = (label: string) =>
    [...el.querySelectorAll('n-section-head')].find((h) => h.querySelector('.label')?.textContent?.trim() === label);
  return { f, el, text, key, rows, row, head };
}

const notion = (state: MCPServer['state'], note?: string): MCPServer => ({
  name: 'notion',
  url: 'https://mcp.notion.com/mcp',
  state,
  tools: 0,
  auth: 'oauth',
  note,
});

describe('a server nobody signed in to', () => {
  it('leaves one thing to do, with its key, and no daemon words', () => {
    const { text, key } = render(notion('needs auth', 'run: nocturn auth notion'));
    expect(text()).toContain('Left to do');
    expect(text()).toContain('Sign in to Notion');
    expect(text()).not.toContain('Server says');
    expect(text()).not.toContain('run: nocturn auth');

    key('Sign in')!.click();
    expect(accounts.connect).toHaveBeenCalledWith('notion');
    // The daemon reloads once the token is stored; a reload now would run before there is one.
    expect(mcp.reload).not.toHaveBeenCalled();
  });

  it('in a browser, says where it can sign in, and offers no key that cannot finish', () => {
    accounts.inApp = false;
    const { text, key } = render(notion('needs auth'));
    expect(text()).toContain(
      'A browser cannot finish signing in to Notion: sign in from the Nocturn app on your phone, or run nocturn auth notion on the machine running Nocturn.',
    );
    expect(key('Sign in')).toBeUndefined();
  });
});

describe('a server that did not connect', () => {
  it('says so in words with Retry, and keeps the error folded in its details, once', () => {
    const { el, text, key } = render(notion('failed', RAW));
    expect(text()).toContain('Notion did not connect.');
    const details = el.querySelector('details');
    expect(details?.open).toBe(false);
    expect(details?.textContent).toContain(RAW);
    expect(text().split('secret not found').length - 1).toBe(1);
    expect(text()).not.toContain('Server says');

    key('Retry')!.click();
    expect(mcp.reload).toHaveBeenCalled();
  });
});

describe('a connected server', () => {
  it('says it is connected in the header, its address once, and its account', () => {
    accounts.accounts.set([{ server: 'notion', connected: true }]);
    const { el, text } = render({ ...notion('connected'), tools: 3 });
    expect(el.querySelector('n-page-header .readout')?.textContent).toContain('connected');
    // The address is said once, as an identifier; the lead is the description.
    expect(text().split('https://mcp.notion.com/mcp').length - 1).toBe(1);
    expect(el.querySelector('.lead')?.textContent).toContain('Search and edit Notion pages');
    expect(el.querySelector('n-fact')?.textContent).toContain('https://mcp.notion.com/mcp');
    expect(text()).toContain('signed in');
  });

  it('lists every tool as a row of its own, with Chat’s cell, each opening its node', () => {
    const { el, row, head } = render({ ...notion('connected'), tools: 3 });
    // The count stands in the section's head, never in a row's kind column.
    expect(head('Tools')?.querySelector('.count')?.textContent?.trim()).toBe('3');
    expect(el.querySelectorAll('n-row .kind').length).toBe(0);

    const cells = ['create_page', 'search', 'delete_page'].map((n) => {
      const r = row(n)!;
      expect(r.querySelector('.name')?.classList).toContain('mono');
      expect(r.classList).toContain('nav');
      return r.querySelector('n-led-cell')?.textContent?.trim();
    });
    expect(cells).toEqual(['ask', 'allow', 'off']);

    row('delete_page')!.click();
    expect(navigator.open).toHaveBeenCalledWith(['/app/permissions/node', 'mcp/notion/delete_page']);
    row('Who else may use them')!.click();
    expect(navigator.open).toHaveBeenLastCalledWith(['/app/permissions/node', 'mcp/notion']);
  });

  it('shows nothing of the catalog’s grants once it is installed', () => {
    const { text } = render({ ...notion('connected'), tools: 3 });
    expect(text()).not.toContain('It will be allowed');
  });
});

describe('a server that has not listed its tools', () => {
  it('says when they will be listed, under a head with no count', () => {
    tree.set({ holders: [{ id: 'chat', kind: 'chat' }], nodes: [] });
    const { text, head } = render(notion('needs auth'));
    expect(head('Tools')?.querySelector('.count')).toBeNull();
    expect(text()).toContain('Its tools are listed once you sign in.');
    expect(text()).toContain('needs sign-in');
  });
});

describe('a catalog entry', () => {
  it('is its product page: what it can do, may reach and needs, who made it, and Install at the foot', () => {
    const { el, text, row, head } = render(null, 'gmail');
    expect(el.querySelector('app-library-product')).not.toBeNull();
    expect(text()).toContain('Plugin + skill · catalog');
    for (const label of ['What it can do', 'What it may reach', 'What you need', 'About']) {
      expect(head(label), label).toBeDefined();
    }
    // As the tree will name them: without the plugin's prefix.
    expect(row('search')).toBeDefined();
    expect(row('read')).toBeDefined();
    expect(text()).toContain('Its own code:');
    expect(text()).toContain('Chat: the 2 tools');
    expect(text()).toContain('not signed');
    expect(text()).toContain('Install into Main');
    // The installed page's parts are not drawn for it.
    expect(head('Tools')).toBeUndefined();
  });
});

describe('a skill', () => {
  it('says whether it is on, reads its instructions, and keeps its switch', () => {
    skills.set([
      { name: 'standup', folder: 'standup', description: 'Writes the standup.', enabled: false, bytes: 620 },
    ]);
    const { el, text, row } = render(null, 'standup');
    expect(el.querySelector('n-page-header .readout')?.textContent).toContain('off');
    expect(el.querySelector('.lead')?.textContent).toContain('Writes the standup.');
    expect(row('SKILL.md')?.querySelector('.sub')?.textContent).toContain('620 B');
    expect(text()).toContain('Use this skill');
    expect(text()).not.toContain('Tools');
  });
});
