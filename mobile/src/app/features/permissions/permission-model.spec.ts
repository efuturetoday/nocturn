import { beforeEach, describe, expect, it } from 'vitest';
import type { PermissionTree, ServerEvent } from '../../core/protocol/nocturn-protocol';
import { DemoDaemon } from '../../core/demo/demo-daemon';
import { resetDemoPermissions } from '../../core/demo/data/permissions';
import {
  allowBlocked,
  cellsBelow,
  columnOf,
  findNode,
  lookOf,
  nodeLink,
  patternLabel,
  holderView,
  holdersOf,
  typeWords,
  summary,
  whereWords,
} from './permission-model';

const T0 = Date.UTC(2026, 7, 7, 9, 0, 0);

/** The demo daemon's tree, as the app receives it. */
function demoTree(): PermissionTree {
  const events: ServerEvent[] = [];
  const queue: (() => void)[] = [];
  const d = new DemoDaemon({ emit: (e) => events.push(e), schedule: (_, fn) => queue.push(fn), now: () => T0 });
  d.handle({ cmd: 'permission.tree', ws: 'main' });
  while (queue.length) queue.shift()!();
  return (events.find((e) => e.type === 'permission.tree') as Extract<ServerEvent, { type: 'permission.tree' }>).tree;
}

beforeEach(() => resetDemoPermissions());

describe('a holder’s column', () => {
  it('cuts the tree into Built-in, one section per MCP server and plugin, and Secrets', () => {
    const col = columnOf(demoTree(), 'chat', { now: T0 });

    expect(col.sections.map((s) => [s.label, s.ident].filter(Boolean).join(' · '))).toEqual([
      'Built-in tools',
      'MCP · github',
      'MCP · portainer',
      'Plugin · db-departures',
      'Plugin · fuel-prices',
      'Plugin · open-meteo',
      'Plugin · weather',
      'Secrets',
    ]);
    expect(col.sections[2].ident).toBe('portainer');
    expect(col.sections[2].count).toBe('3 tools');
    expect(col.sections[1].count).toBe('7 tools');
    const http = col.sections[0].rows.filter((r) => r.node.id === 'builtin/http_read');
    expect(http.map((r) => r.name)).toEqual([
      'http_read',
      'Any host',
      '*.home.example',
      'api.dhl.com',
      'api.example-flights.com',
      'github.com',
    ]);
    expect(http.at(-1)!.guide).toBe('last');
  });

  it('tells default, set, timed and locked apart by shape', () => {
    const rows = columnOf(demoTree(), 'chat', { now: T0 }).sections.flatMap((s) => s.rows);
    const at = (name: string) => rows.find((r) => r.name === name)!.look;

    expect(at('http_read')).toMatchObject({ variant: 'default', word: 'ask' });
    expect(at('*.home.example')).toMatchObject({ variant: 'set', word: 'allow' });
    expect(at('github.com')).toMatchObject({ variant: 'timed', word: 'allow', detail: '1h' });
    expect(at('http_write')).toMatchObject({ variant: 'locked', word: 'ask' });
  });

  it('leaves out what an agent has nothing at, and says how much', () => {
    const col = columnOf(demoTree(), 'agent:backup', { now: T0 });
    const names = col.sections.flatMap((s) => s.rows).map((r) => r.name);

    expect(names).toEqual(['file_read', 'http_read', '*.home.example']);
    expect(col.hidden).toBeGreaterThan(0);
    expect(columnOf(demoTree(), 'agent:backup', { now: T0, showAll: true }).hidden).toBe(0);
  });

  it('filters by changed, timed and allowed, keeping a tool for its targets', () => {
    const tree = demoTree();
    const names = (filter: 'changed' | 'timed' | 'allowed') =>
      columnOf(tree, 'chat', { now: T0, filter }).sections.flatMap((s) => s.rows.map((r) => r.name));

    expect(names('timed')).toEqual(['http_read', 'github.com', 'add_issue_comment']);
    expect(names('changed')).toContain('remove_stack');
    expect(names('changed')).not.toContain('file_read');
    expect(names('allowed')).toContain('list_stacks');
    expect(names('allowed')).not.toContain('deploy_stack');
  });

  it('marks an allowed “*” as a blank cheque', () => {
    const rows = columnOf(demoTree(), 'agent:morning-briefing', { now: T0 }).sections.flatMap((s) => s.rows);

    expect(rows.find((r) => r.pattern === '*')).toMatchObject({ name: 'Any host', warn: 'blank cheque' });
  });

  it('sums a column in one sentence', () => {
    expect(summary('Chat', { allow: 9, ask: 6, off: 3 })).toBe(
      'Chat may do 9 things without asking, asks for 6, and 3 are off.',
    );
  });
});

describe('one node', () => {
  it('offers no Allow on a tool with targets, a group, or a chat place locked to ask', () => {
    const tree = demoTree();
    const http = findNode(tree, 'builtin/http_read')!.node;

    expect(allowBlocked(http, null, 'chat', false)).toContain('covers no host');
    expect(allowBlocked(http, '*.home.example', 'chat', false)).toBeNull();
    expect(allowBlocked(findNode(tree, 'mcp/portainer')!.node, null, 'chat', false)).toContain('not inherited');
    expect(allowBlocked(findNode(tree, 'builtin/file_read')!.node, null, 'chat', true)).toContain('Always ask');
    expect(allowBlocked(findNode(tree, 'builtin/file_read')!.node, null, 'agent:backup', true)).toBeNull();
  });

  it('gives a pattern no rule names what the tool gives an unlisted target, Allow as Ask', () => {
    const tree = demoTree();
    const below = cellsBelow(findNode(tree, 'builtin/file_read')!.node);

    expect(below.find((c) => c.holder === 'chat')).toMatchObject({ cell: 'ask', origin: 'default' });
  });

  it('says where a value came from in words', () => {
    const chats = [{ id: 'f7e8d9c0b1a2', name: 'Cheapest week to fly to Lisbon' }] as never;
    expect(whereWords({ holder: 'chat', cell: 'allow', origin: 'set', source: 'owner', where: '' })).toBe('Set by you');
    expect(
      whereWords(
        { holder: 'chat', cell: 'allow', origin: 'set', source: 'answer in chat f7e8d9c0b1a2', where: '' },
        chats,
      ),
    ).toBe('Set by your answer in “Cheapest week to fly to Lisbon”');
    expect(whereWords({ holder: 'x', cell: 'off', origin: 'none', where: '' })).toBe('Nothing by default');
  });

  it('links a node by its path as one segment and its pattern as a query', () => {
    expect(nodeLink('mcp/portainer')).toEqual({ commands: ['/app/permissions/node', 'mcp/portainer'] });
    expect(nodeLink('builtin/http_read', '*')).toEqual({
      commands: ['/app/permissions/node', 'builtin/http_read'],
      queryParams: { target: '*' },
    });
  });

  it('calls the patterns by what they are', () => {
    expect(patternLabel('*', 'host')).toBe('Any host');
    expect(patternLabel('', 'address')).toBe('Anyone else');
    expect(typeWords('address').plural).toBe('Recipients');
    expect(lookOf({ holder: 'x', cell: 'off', origin: 'none', where: '' }, false, T0).variant).toBe('default');
  });
});

describe('the holders', () => {
  // The app read a holder's kind off its string and called everything it did not know "Chat": the
  // matrix showed a widget's and a watch's column as Chat.
  it('are named by the kind the tree sends, a widget and a watch as themselves', () => {
    const widget = holderView({ id: 'widget:fuel-prices/cheapest', kind: 'widget' });
    const watch = holderView({ id: 'watch:parcel', kind: 'watch' });
    expect([widget.label, widget.cap, widget.group]).toEqual(['fuel-prices/cheapest', 'widget', 'standing']);
    expect([watch.label, watch.cap, watch.group]).toEqual(['parcel', 'watch', 'standing']);
    const tree = demoTree();
    for (const h of holdersOf(tree)) {
      if (h.kind !== 'chat') expect(h.label, h.id).not.toBe('Chat');
    }
  });

  it('a kind this build does not know is shown under its id, never as a chat', () => {
    const h = holderView({ id: 'outpost:garage', kind: 'outpost' as never });
    expect([h.label, h.group]).toEqual(['outpost:garage', 'other']);
  });

  it('are sorted by group: built in, agents, widgets and watches, devices, extensions', () => {
    const tree = { ...demoTree() };
    tree.holders = [
      { id: 'ext:a', kind: 'ext' },
      { id: 'watch:w', kind: 'watch' },
      { id: 'remote:d', kind: 'remote' },
      { id: 'voice', kind: 'voice' },
      { id: 'widget:x', kind: 'widget' },
      { id: 'agent:b', kind: 'agent' },
      { id: 'chat', kind: 'chat' },
    ];
    expect(holdersOf(tree).map((h) => h.id)).toEqual([
      'chat',
      'voice',
      'agent:b',
      'widget:x',
      'watch:w',
      'remote:d',
      'ext:a',
    ]);
  });

  it('an extension’s own code lists only what it can reach', () => {
    const tree = demoTree();
    const col = columnOf(tree, 'ext:weather', { now: T0, showAll: true });
    const names = col.sections.flatMap((s) => s.rows.map((r) => r.node.id));
    expect(names).toContain('builtin/http_read');
    expect(names).not.toContain('mcp/github/merge_pull_request');
  });
});
