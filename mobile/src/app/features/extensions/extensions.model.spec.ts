import { describe, expect, it } from 'vitest';
import type {
  LibraryCatalog,
  LibraryEntry,
  MCPServer,
  PermissionCell,
  PermissionNode,
  PermissionTree,
  Plugin,
  Skill,
} from '../../core/protocol/nocturn-protocol';
import {
  carriesWords,
  cellOf,
  KINDS,
  kindWord,
  meaningOf,
  passes,
  primaryKind,
  grantsOf,
  installedFor,
  installedSub,
  leftToDo,
  matches,
  mergeInstalled,
  needOf,
  ownToolName,
  signInFrom,
  sizeWord,
  standingOf,
  stripFrontmatter,
  treeTools,
} from './extensions.model';

const skill = (name: string, extra: Partial<Skill> = {}): Skill => ({
  name,
  folder: name,
  enabled: true,
  bytes: 1,
  ...extra,
});
const plugin = (name: string): Plugin => ({ name, tools: 3 });
const server = (name: string, state: MCPServer['state'], extra: Partial<MCPServer> = {}): MCPServer => ({
  name,
  url: `https://${name}.example/mcp`,
  state,
  tools: 0,
  auth: 'none',
  ...extra,
});
const gmail: LibraryEntry = {
  id: 'gmail',
  title: 'Gmail',
  description: 'Mail',
  carries: ['plugin', 'skill'],
  tools: ['a', 'b', 'c'],
  toolInfo: ['a', 'b', 'c'].map((name) => ({ name, chat: 'allow' as const })),
  uses: ['http_read'],
  hosts: ['gmail.googleapis.com'],
  scopes: ['readonly'],
  skill: '---\nname: gmail\n---\n# Gmail',
};

const catalog: LibraryCatalog = { type: 'library.catalog', version: '1', entries: [gmail] };

describe('kinds', () => {
  it('says what an extension is first: a server, else a plugin, else a skill', () => {
    expect(primaryKind(['plugin', 'skill'])).toBe('plugin');
    expect(primaryKind(['skill'])).toBe('skill');
    expect(primaryKind(['mcp', 'skill'])).toBe('mcp');
    expect(kindWord(['plugin', 'skill'])).toBe('plugin');
    expect(carriesWords(['mcp'])).toBe('MCP server');
    expect(carriesWords(['plugin', 'skill'])).toBe('Plugin + skill');
  });

  it('filters by what it is first, so a plugin with its skill is no skill', () => {
    expect(passes(['plugin', 'skill'], 'plugin')).toBe(true);
    expect(passes(['plugin', 'skill'], 'skill')).toBe(false);
    expect(passes(['skill'], 'all')).toBe(true);
  });

  it('says each kind in one line, and that a plugin brings instructions when it does', () => {
    expect(meaningOf(['skill'])).toBe(KINDS.skill.meaning);
    expect(meaningOf(['plugin', 'skill'])).toContain(KINDS.plugin.meaning);
    expect(meaningOf(['plugin', 'skill'])).toContain('instructions');
    expect(meaningOf([])).toBe('');
  });
});

describe('mergeInstalled', () => {
  it('makes one row of a plugin and the skill in its folder', () => {
    const rows = mergeInstalled([skill('gmail', { partOf: 'gmail' }), skill('standup')], [plugin('gmail')], [], null);
    expect(rows.map((r) => [r.id, r.kinds])).toEqual([
      ['gmail', ['plugin', 'skill']],
      ['standup', ['skill']],
    ]);
  });

  it('orders servers, plugins, skills and takes the title from the catalog', () => {
    const rows = mergeInstalled([skill('a')], [plugin('gmail')], [server('z', 'connected')], catalog);
    expect(rows.map((r) => r.id)).toEqual(['z', 'gmail', 'a']);
    expect(rows[1].title).toBe('Gmail');
  });
});

describe('rows', () => {
  it('a server that needs sign-in shows one action and no cell', () => {
    const [row] = mergeInstalled([], [], [server('linear', 'needs auth')], null);
    expect(needOf(row)).toBe('sign-in');
    expect(cellOf(row)).toBeNull();
    expect(installedSub(row)).toBe('Sign in to use it');
  });

  it('a plugin says what it brings; its kind column says what it is', () => {
    const [row] = mergeInstalled([skill('gmail')], [plugin('gmail')], [], catalog);
    expect(kindWord(row.kinds)).toBe('plugin');
    expect(installedSub(row)).toBe('3 tools · with instructions');
    const [alone] = mergeInstalled([], [plugin('fuel')], [], null);
    expect(installedSub(alone)).toBe('3 tools');
  });

  it('an off skill is an off cell', () => {
    const [row] = mergeInstalled([skill('standup', { enabled: false })], [], [], null);
    expect(cellOf(row)).toEqual({ state: 'off', word: 'off' });
  });
});

describe('signing in', () => {
  it('finishes in the app for a server the daemon signs in to, nowhere in a browser, on the server for its own client', () => {
    expect(signInFrom('notion', true, ['notion'])).toBe('here');
    expect(signInFrom('notion', true, null)).toBe('here');
    expect(signInFrom('notion', false, ['notion'])).toBe('app-or-server');
    expect(signInFrom('acme', true, ['notion'])).toBe('server');
    expect(signInFrom('acme', false, ['notion'])).toBe('server');
  });

  it('is a key only where it can finish; elsewhere the row says so with a cell', () => {
    const [row] = mergeInstalled([], [], [server('notion', 'needs auth')], null);
    expect(needOf(row, 'app-or-server')).toBeNull();
    expect(cellOf(row, 'app-or-server')).toEqual({ state: 'ask', word: 'sign in' });
    expect(cellOf(row, 'here')).toBeNull();
  });
});

describe('what is left', () => {
  const notionEntry: LibraryEntry = { id: 'notion', title: 'Notion', description: '', carries: ['mcp'] };
  const notion = (state: MCPServer['state'], note?: string) =>
    mergeInstalled([], [], [server('notion', state, { note })], {
      type: 'library.catalog',
      version: '1',
      entries: [notionEntry],
    })[0];

  it('is one sign-in with its key, by the title, for a server nobody signed in to', () => {
    expect(leftToDo(notion('needs auth', 'run: nocturn auth notion'))).toEqual([
      { text: 'Sign in to Notion', action: 'sign-in' },
    ]);
  });

  it('says in a browser, in one sentence, the two ways that work', () => {
    const [t, ...rest] = leftToDo(notion('needs auth'), 'app-or-server');
    expect(rest).toEqual([]);
    expect(t.action).toBeUndefined();
    expect(t.text).toBe(
      'A browser cannot finish signing in to Notion: sign in from the Nocturn app on your phone, or run nocturn auth notion on the machine running Nocturn.',
    );
  });

  it('says where a server with its own client signs in', () => {
    expect(leftToDo(notion('needs auth'), 'server')).toEqual([
      { text: 'Sign in to Notion by running nocturn auth notion on the machine running Nocturn.' },
    ]);
  });

  it('keeps a failure in words with Retry, and the error only as its details', () => {
    const raw = 'mcp: connect notion: credential injection: secret not found';
    const row = notion('failed', raw);
    expect(leftToDo(row)).toEqual([{ text: 'Notion did not connect.', action: 'retry', details: raw }]);
    expect(installedSub(row)).toBe('Did not connect');
  });

  it('is one row for a server whose token is missing, not a Retry', () => {
    const row = mergeInstalled(
      [],
      [],
      [server('notion', 'failed', { note: 'not found', auth: 'token', needsCredential: true })],
      {
        type: 'library.catalog',
        version: '1',
        entries: [notionEntry],
      },
    )[0];
    expect(leftToDo(row)).toEqual([{ text: 'Notion needs a token to connect', action: 'credential' }]);
  });

  it('names the account of a plugin', () => {
    const [plug] = mergeInstalled([], [plugin('gmail')], [], catalog);
    expect(leftToDo(plug)).toEqual([{ text: 'Connect its account on the machine running Nocturn to finish.' }]);
  });

  it('is empty when nothing is', () => {
    const [row] = mergeInstalled([skill('x')], [], [], null);
    expect(leftToDo(row)).toEqual([]);
  });
});

describe('grants and matching', () => {
  it('says what a plugin may do in the tree words', () => {
    expect(grantsOf(gmail).map((g) => [g.lead, g.code, g.cell.word])).toEqual([
      ['Its own code:', 'http_read', 'allow'],
      ['Secret', 'gmail-oauth', 'allow'],
      ['Chat: the 3 tools', undefined, 'allow'],
    ]);
    // The last line is Chat's cell at the tools, which a page listing them shows on each.
    expect(grantsOf(gmail).map((g) => !!g.tools)).toEqual([false, false, true]);
  });

  it('says the chat’s cell at the tools as the daemon’s default layer gives it, never a word of its own', () => {
    const chatLine = (e: Partial<LibraryEntry>) =>
      grantsOf({ id: 'x', title: 'X', description: '', carries: ['plugin'], ...e }).at(-1)!.cell;
    // A plugin's tools are the chat's, whatever the entry is.
    expect(chatLine({ toolInfo: [{ name: 'x_a', chat: 'allow' }] })).toEqual({ state: 'allow', word: 'allow' });
    // What the daemon says wins: a default that asks is shown asking, one that allows a server's is shown allowing.
    expect(chatLine({ toolInfo: [{ name: 'x_a', chat: 'ask' }] })).toEqual({ state: 'ask', word: 'ask' });
    expect(chatLine({ carries: ['mcp'], serverChat: 'allow' })).toEqual({ state: 'allow', word: 'allow' });
    expect(chatLine({ carries: ['mcp'], serverChat: 'ask' })).toEqual({ state: 'ask', word: 'ask' });
    // Tools that differ say so; a daemon that says nothing is shown the cautious word.
    expect(
      chatLine({
        toolInfo: [
          { name: 'x_a', chat: 'allow' },
          { name: 'x_b', chat: 'ask' },
        ],
      }).word,
    ).toBe('per tool');
    expect(chatLine({}).word).toBe('ask');
  });

  it('finds the installed counterpart by folder or by skill name', () => {
    const rows = mergeInstalled([skill('gmail')], [], [], null);
    expect(installedFor(gmail, rows)?.id).toBe('gmail');
  });

  it('searches case-insensitively', () => {
    expect(matches('GIT', 'commit-messages', 'git')).toBe(true);
    expect(matches('x', 'abc')).toBe(false);
  });
});

describe('stripFrontmatter', () => {
  it('drops the preamble and keeps the text', () => {
    expect(stripFrontmatter('---\nname: x\ndescription: y\n---\n\n# Title\nBody')).toBe('# Title\nBody');
  });
  it('leaves text without a preamble alone', () => {
    expect(stripFrontmatter('# Title')).toBe('# Title');
  });
});

describe('how an installed extension stands', () => {
  const one = (s: MCPServer) => mergeInstalled([], [], [s], null)[0];

  it('says a server by its handshake, with an LED of its own for each', () => {
    expect(standingOf(one(server('a', 'connected')))).toEqual({ state: 'allow', word: 'connected' });
    expect(standingOf(one(server('a', 'connecting')))).toEqual({ state: 'ask', word: 'connecting' });
    expect(standingOf(one(server('a', 'needs auth')))).toEqual({ state: 'ask', word: 'needs sign-in' });
    expect(standingOf(one(server('a', 'failed')))).toEqual({ state: 'danger', word: 'failed' });
  });

  it('says a skill alone on or off, the off LED hollow', () => {
    const [off] = mergeInstalled([skill('s', { enabled: false })], [], [], null);
    expect(standingOf(off)).toEqual({ state: 'off', word: 'off', hollow: true });
    const [on] = mergeInstalled([skill('s')], [], [], null);
    expect(standingOf(on).word).toBe('on');
  });
});

describe("an extension's tools in the tree", () => {
  const c = (holder: string, cell: PermissionCell['cell'], origin: PermissionCell['origin']): PermissionCell => ({
    holder,
    cell,
    origin,
    where: '',
  });
  const tool = (
    id: string,
    chat: PermissionCell['cell'],
    origin: PermissionCell['origin'] = 'default',
  ): PermissionNode => ({
    id,
    name: id.slice(id.lastIndexOf('/') + 1),
    kind: 'tool',
    cells: [c('chat', chat, origin), c('voice', 'off', 'default')],
  });
  const group = (id: string, children: PermissionNode[]): PermissionNode => ({
    id,
    name: id.slice(id.lastIndexOf('/') + 1),
    kind: 'group',
    cells: [c('chat', 'ask', 'default'), c('voice', 'off', 'default')],
    children,
  });
  const tree: PermissionTree = {
    holders: [
      { id: 'chat', kind: 'chat' },
      { id: 'voice', kind: 'voice' },
    ],
    nodes: [
      group('mcp', [
        group('mcp/github', [
          tool('mcp/github/create_issue', 'allow', 'set'),
          tool('mcp/github/list_issues', 'allow'),
          tool('mcp/github/merge_pull_request', 'off', 'set'),
        ]),
        group('mcp/other', [tool('mcp/other/x', 'ask')]),
      ]),
      group('plugin', [group('plugin/gmail', [tool('plugin/gmail/search', 'ask')])]),
    ],
  };

  it("lists a server's tools with Chat's cells, and nothing of another server", () => {
    const github = mergeInstalled([], [], [server('github', 'connected', { tools: 3 })], null)[0];
    const rows = treeTools(tree, github, 0)!;
    expect(rows.map((r) => [r.name, r.node.id, r.look.word, r.look.variant])).toEqual([
      ['create_issue', 'mcp/github/create_issue', 'allow', 'set'],
      ['list_issues', 'mcp/github/list_issues', 'allow', 'default'],
      ['merge_pull_request', 'mcp/github/merge_pull_request', 'off', 'set'],
    ]);
    // An MCP tool allowed with no target named is a blank cheque, as the tree says it.
    expect(rows[0].warn).toBe('no target named · blank cheque');
  });

  it("lists a plugin's under plugin/<name>", () => {
    const gm = mergeInstalled([], [plugin('gmail')], [], null)[0];
    expect(treeTools(tree, gm, 0)!.map((r) => r.node.id)).toEqual(['plugin/gmail/search']);
  });

  it('has none for a server the tree does not hold yet, or a skill', () => {
    const linear = mergeInstalled([], [], [server('linear', 'needs auth')], null)[0];
    expect(treeTools(tree, linear, 0)).toBeNull();
    expect(treeTools(tree, mergeInstalled([skill('s')], [], [], null)[0], 0)).toBeNull();
  });

  it("names a catalog tool as the tree will, without its extension's prefix", () => {
    expect(ownToolName('gmail', 'gmail_search')).toBe('search');
    expect(ownToolName('gmail', 'search_mail')).toBe('search_mail');
  });

  it('says a size short', () => {
    expect(sizeWord(620)).toBe('620 B');
    expect(sizeWord(1_840)).toBe('1.8 KB');
    expect(sizeWord(24_400)).toBe('24 KB');
  });
});
