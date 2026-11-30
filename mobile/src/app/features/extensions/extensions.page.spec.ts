import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import {
  ActionSheetController,
  IonContent,
  IonModal,
  IonRefresher,
  IonRefresherContent,
  NavController,
} from '@ionic/angular/standalone';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { LibraryCatalog, MCPServer } from '../../core/protocol/nocturn-protocol';
import { AccountsService } from '../../core/services/accounts.service';
import { ConnectionService } from '../../core/services/connection.service';
import { LibraryService } from '../../core/services/library.service';
import { McpService } from '../../core/services/mcp.service';
import { PluginService } from '../../core/services/plugin.service';
import { SkillService } from '../../core/services/skill.service';
import { WorkspaceService } from '../../core/services/workspace.service';
import { ExtensionsPage } from './extensions.page';
import { BuiltInExtensions } from './built-in/built-in';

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
  ],
};

interface SheetButton {
  text: string;
  role?: string;
  handler?: () => void;
}

const servers = signal<MCPServer[]>([]);
let buttons: SheetButton[] = [];
const sheets = {
  create: vi.fn(async (o: { buttons: SheetButton[] }) => {
    buttons = o.buttons;
    return { present: async () => undefined };
  }),
};

beforeEach(() => {
  servers.set([]);
  buttons = [];
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      {
        provide: AccountsService,
        useValue: { inApp: true, loaded: signal(true), accounts: signal([]), busy: signal(false), connect: vi.fn() },
      },
      { provide: McpService, useValue: { servers, reload: vi.fn() } },
      {
        provide: LibraryService,
        useValue: {
          catalog: signal(CATALOG),
          unavailable: signal(null),
          loading: signal(false),
          version: signal('1'),
          list: vi.fn(),
          refresh: vi.fn(),
        },
      },
      { provide: PluginService, useValue: { plugins: signal([]) } },
      { provide: SkillService, useValue: { skills: signal([]) } },
      {
        provide: ConnectionService,
        useValue: { connected: signal(true), state: signal('connected'), currentUrl: signal('ws://homelab:8788/ws') },
      },
      { provide: WorkspaceService, useValue: { activeTitle: signal('Main') } },
      { provide: BuiltInExtensions, useValue: { rows: signal([]) } },
      { provide: ActionSheetController, useValue: sheets },
      { provide: NavController, useValue: {} },
    ],
  });
  // Ionic's content, modal and refresher need a browser's layout; the page's own markup is under test.
  TestBed.overrideComponent(ExtensionsPage, {
    remove: { imports: [IonContent, IonModal, IonRefresher, IonRefresherContent] },
  });
});

function render() {
  const f = TestBed.createComponent(ExtensionsPage);
  f.detectChanges();
  const el = f.nativeElement as HTMLElement;
  const page = f.componentInstance as unknown as {
    segment: { (): string | null; set(v: string): void };
    filter: { set(v: string): void };
    adding: () => boolean;
  };
  // The pane of the tab shown: its neighbour is rendered beside it.
  const pane = () => {
    const tab = el.querySelector('[role=tab][aria-selected=true]')!;
    return el.querySelector(`[id="${tab.getAttribute('aria-controls')}"]`)!;
  };
  const addRows = () =>
    [...pane().querySelectorAll('n-row.action')].filter((r) => r.textContent!.includes('MCP server'));
  return { f, el, page, pane, addRows };
}

describe('the Extensions header', () => {
  it('has an Add key that offers an MCP server by address or the Library', async () => {
    const { f, el, page } = render();
    el.querySelector<HTMLButtonElement>('button[aria-label="Add"]')!.click();
    await f.whenStable();
    expect(buttons.map((b) => b.text)).toEqual(['MCP server by address', 'Browse the library', 'Cancel']);

    buttons[0].handler!();
    expect(page.adding()).toBe(true);
    buttons[1].handler!();
    expect(page.segment()).toBe('library');
  });
});

describe('the add row', () => {
  it('ends the Installed list when nothing is installed, under the MCP filter too', () => {
    const { f, page, pane, addRows } = render();
    expect(pane().textContent).toContain('Nothing installed');
    expect(addRows()).toHaveLength(1);

    page.filter.set('mcp');
    f.detectChanges();
    expect(addRows()).toHaveLength(1);
  });

  it('ends the Installed list when servers are installed', () => {
    servers.set([{ name: 'notion', url: 'https://mcp.notion.com/mcp', state: 'connected', tools: 3, auth: 'none' }]);
    const { addRows } = render();
    expect(addRows()).toHaveLength(1);
  });

  it('stands at the foot of the Library, whatever it shows', () => {
    const { f, page, addRows } = render();
    page.segment.set('library');
    f.detectChanges();
    expect(addRows()).toHaveLength(1);
  });
});
