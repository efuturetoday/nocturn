import { beforeEach, describe, expect, it } from 'vitest';
import type {
  ClientCommand,
  PermissionCell,
  PermissionNode,
  PermissionTree,
  ServerEvent,
} from '../../protocol/nocturn-protocol';
import { DemoDaemon } from '../demo-daemon';
import { DEMO_REMOTE, DEMO_TICK_CHAT, resetDemoPermissions } from './permissions';

const WS = 'main';
const T0 = Date.UTC(2026, 7, 7, 9, 0, 0);

/** A daemon whose schedule drains in time order; `run` plays commands and returns what it said. */
function daemon(start = T0) {
  const events: ServerEvent[] = [];
  const queue: { at: number; seq: number; fn: () => void }[] = [];
  let clock = 0;
  let order = 0;
  const d = new DemoDaemon({
    emit: (e) => events.push(e),
    schedule: (delayMs, fn) => queue.push({ at: clock + delayMs, seq: order++, fn }),
    now: () => start + clock,
  });
  return {
    events,
    run(...cmds: ClientCommand[]): ServerEvent[] {
      const from = events.length;
      for (const cmd of cmds) d.handle(cmd);
      while (queue.length) {
        queue.sort((a, b) => a.at - b.at || a.seq - b.seq);
        const next = queue.shift()!;
        clock = next.at;
        next.fn();
      }
      return events.slice(from);
    },
    tree(): PermissionTree {
      const e = this.run({ cmd: 'permission.tree', ws: WS }).filter((x) => x.type === 'permission.tree');
      return (e.at(-1) as Extract<ServerEvent, { type: 'permission.tree' }>).tree;
    },
  };
}

function node(tree: PermissionTree, id: string, pattern?: string): PermissionNode {
  const walk = (ns: PermissionNode[]): PermissionNode | undefined => {
    for (const n of ns) {
      if (n.id === id && (pattern === undefined ? n.kind !== 'target' : n.pattern === pattern)) return n;
      const f = walk(n.children ?? []);
      if (f) return f;
    }
    return undefined;
  };
  const n = walk(tree.nodes);
  if (!n) throw new Error(`no ${id} ${pattern ?? ''}`);
  return n;
}

function cell(tree: PermissionTree, holder: string, id: string, pattern?: string): PermissionCell {
  return node(tree, id, pattern).cells.find((c) => c.holder === holder)!;
}

const errors = (events: ServerEvent[]): string[] =>
  events.filter((e): e is Extract<ServerEvent, { type: 'error' }> => e.type === 'error').map((e) => e.text);

beforeEach(() => resetDemoPermissions());

describe('the demo permission tree', () => {
  it('is the concept’s Homelab: built-ins with targets, portainer, a plugin, two secrets', () => {
    const tree = daemon().tree();

    expect(tree.nodes.map((n) => n.id)).toEqual(['builtin', 'mcp', 'plugin', 'secret']);
    expect(tree.holders).toContainEqual({ id: 'agent:backup', kind: 'agent' });
    expect(tree.holders).toContainEqual({ id: `remote:${DEMO_REMOTE}`, kind: 'remote' });
    expect(node(tree, 'builtin/http_read').type).toBe('host');
    expect(node(tree, 'builtin/mail_send').type).toBe('address');
    expect(node(tree, 'mcp/portainer').children!.map((c) => c.name)).toEqual([
      'deploy_stack',
      'list_stacks',
      'remove_stack',
    ]);
    expect(node(tree, 'secret/portainer-api').destinations).toEqual(['portainer.home.example']);
    expect(node(tree, 'builtin/http_read').children!.map((c) => c.pattern)).toEqual([
      '*',
      '*.home.example',
      'api.dhl.com',
      'api.example-flights.com',
      'github.com',
    ]);
  });

  it('answers “what may backup do?”: what it was given, nothing else', () => {
    const tree = daemon().tree();

    expect(cell(tree, 'agent:backup', 'builtin/file_read')).toMatchObject({ cell: 'allow', origin: 'set' });
    expect(cell(tree, 'agent:backup', 'builtin/http_read', '*.home.example')).toMatchObject({
      cell: 'allow',
      origin: 'set',
    });
    expect(cell(tree, 'agent:backup', 'builtin/http_read')).toMatchObject({ cell: 'off', origin: 'none' });
    expect(cell(tree, 'agent:backup', 'mcp/portainer/deploy_stack')).toMatchObject({ cell: 'off', origin: 'none' });
  });

  it('answers “who may deploy a stack?”: chat asks and is locked, nobody else may', () => {
    const tree = daemon().tree();
    const deploy = node(tree, 'mcp/portainer/deploy_stack');

    expect(deploy.locked).toBe(true);
    expect(deploy.cells.filter((c) => c.cell !== 'off').map((c) => c.holder)).toEqual(['chat']);
    expect(cell(tree, 'chat', 'mcp/portainer/deploy_stack')).toMatchObject({ cell: 'ask', origin: 'set' });
    expect(cell(tree, 'voice', 'mcp/portainer/deploy_stack')).toMatchObject({ cell: 'off', origin: 'default' });
  });

  it('shows a chat’s timed grant in the chat column, and ends it', () => {
    const d = daemon();
    const github = cell(d.tree(), 'chat', 'builtin/http_read', 'github.com');

    expect(github.ticks).toEqual([{ chat: DEMO_TICK_CHAT, until: new Date(T0 + 68 * 60_000).toISOString() }]);
    expect(github.where).toContain(`in chat ${DEMO_TICK_CHAT}`);

    const out = d.run({
      cmd: 'permission.end',
      ws: WS,
      chat: DEMO_TICK_CHAT,
      node: 'builtin/http_read',
      target: 'github.com',
    });
    expect(out.map((e) => e.type)).toEqual(['permission.changed']);
    expect(node(d.tree(), 'builtin/http_read').children!.some((c) => c.pattern === 'github.com')).toBe(false);
  });

  it('never inherits Allow: Allow on a group leaves its tools as they were', () => {
    const d = daemon();
    d.run({ cmd: 'permission.set', ws: WS, holder: 'voice', node: 'builtin', cell: 'allow' });
    const tree = d.tree();

    expect(cell(tree, 'voice', 'builtin')).toMatchObject({ cell: 'allow', origin: 'set' });
    expect(cell(tree, 'voice', 'builtin/http_write')).toMatchObject({ cell: 'off', origin: 'default' });
  });

  it('warns that Allow on a tool with targets covers none, and keeps its targets asking', () => {
    const d = daemon();
    const out = d.run({
      cmd: 'permission.set',
      ws: WS,
      holder: 'agent:backup',
      node: 'builtin/http_write',
      cell: 'allow',
    });
    const saved = out.find((e) => e.type === 'permission.saved') as Extract<ServerEvent, { type: 'permission.saved' }>;

    expect(saved.warn).toContain('covers no target');
    expect(saved.rule).toEqual({ node: 'builtin/http_write', holder: 'agent:backup', cell: 'allow', source: 'owner' });
  });

  it('allows every target only on the explicit “*”', () => {
    const d = daemon();
    d.run({
      cmd: 'permission.set',
      ws: WS,
      holder: 'agent:backup',
      node: 'builtin/http_write',
      target: '*',
      cell: 'allow',
    });

    expect(cell(d.tree(), 'agent:backup', 'builtin/http_write', '*')).toMatchObject({ cell: 'allow', origin: 'set' });
  });

  it('refuses what the daemon refuses, and stores nothing', () => {
    const d = daemon();
    const before = JSON.stringify(d.tree());
    const out = d.run(
      { cmd: 'permission.set', ws: WS, holder: `chat:${DEMO_TICK_CHAT}`, node: 'builtin/http_read', cell: 'allow' },
      { cmd: 'permission.set', ws: WS, holder: 'chat', node: 'builtin/http_write', cell: 'allow', lock: true },
      { cmd: 'permission.set', ws: WS, holder: 'chat', node: 'secret/portainer-api', target: 'x', cell: 'ask' },
      { cmd: 'permission.set', ws: WS, holder: 'chat', node: 'builtin/file_read', target: 'x', cell: 'ask' },
      { cmd: 'permission.set', ws: WS, holder: 'chat', node: 'mcp/portainer', target: 'x', cell: 'ask' },
      { cmd: 'permission.set', ws: WS, holder: 'chat', node: 'builtin/nothing', cell: 'ask' },
      { cmd: 'permission.set', ws: WS, holder: 'nobody', node: 'builtin/http_read', cell: 'ask' },
    );

    expect(errors(out)).toEqual([
      expect.stringContaining("a chat's own column"),
      expect.stringContaining('a lock holds Off or Ask'),
      expect.stringContaining('a secret has destinations'),
      expect.stringContaining('has no targets'),
      expect.stringContaining('is a group'),
      expect.stringContaining('no node "builtin/nothing"'),
      expect.stringContaining('unknown holder'),
    ]);
    expect(errors(out).every((t) => t.startsWith('permission.set: '))).toBe(true);
    expect(JSON.stringify(d.tree())).toBe(before);
  });

  it('keeps a changed cell when the daemon is made again', () => {
    daemon().run({ cmd: 'permission.set', ws: WS, holder: 'voice', node: 'mcp/portainer/list_stacks', cell: 'ask' });

    expect(cell(daemon().tree(), 'voice', 'mcp/portainer/list_stacks')).toMatchObject({ cell: 'ask', origin: 'set' });
  });

  it('clears a rule back to what lies above', () => {
    const d = daemon();
    d.run({ cmd: 'permission.clear', ws: WS, holder: 'chat', node: 'mcp/portainer/remove_stack' });

    expect(cell(d.tree(), 'chat', 'mcp/portainer/remove_stack')).toMatchObject({ cell: 'ask', origin: 'default' });
  });

  it('serves the chat columns as the grant list', () => {
    const out = daemon().run({ cmd: 'grant.list', ws: WS });
    const list = out.find((e) => e.type === 'grant.list') as Extract<ServerEvent, { type: 'grant.list' }>;

    expect(list.items.find((g) => g.chat === DEMO_TICK_CHAT)).toMatchObject({
      node: 'builtin/http_read',
      target: 'github.com',
    });
    expect(list.items.some((g) => g.target === '*.home.example' && !g.chat)).toBe(true);
  });
});

describe('an agent’s request in the demo', () => {
  it('sets what backup asks for beside what it has', () => {
    const out = daemon().run({ cmd: 'agent.request', ws: WS, name: 'backup' });
    const req = out.find((e) => e.type === 'agent.request') as Extract<ServerEvent, { type: 'agent.request' }>;

    expect(req.request.tools).toEqual([
      { tool: 'file_read', requested: true, proposed: 'allow', has: 'allow' },
      { tool: 'http_read', requested: true, proposed: 'ask', has: 'allow' },
      { tool: 'http_write', requested: true, proposed: 'ask', pending: true },
      { tool: 'mail_send', requested: true, proposed: 'ask', pending: true },
    ]);
  });

  it('accepts with the owner’s own cells, Allow on a tool with targets as “*”', () => {
    const d = daemon();
    const out = d.run({
      cmd: 'agent.accept',
      ws: WS,
      name: 'backup',
      cells: { mail_send: 'off', http_write: 'allow' },
    });
    const req = out.find((e) => e.type === 'agent.request') as Extract<ServerEvent, { type: 'agent.request' }>;
    const tree = d.tree();

    expect(req.request.tools.filter((t) => t.pending)).toEqual([]);
    expect(cell(tree, 'agent:backup', 'builtin/mail_send')).toMatchObject({ cell: 'off', origin: 'set' });
    expect(cell(tree, 'agent:backup', 'builtin/http_write', '*')).toMatchObject({ cell: 'allow', origin: 'set' });
    expect(cell(tree, 'agent:backup', 'builtin/http_read', '*.home.example')).toMatchObject({ cell: 'allow' });
  });

  it('refuses a cell for a tool the agent did not request', () => {
    const out = daemon().run({ cmd: 'agent.accept', ws: WS, name: 'backup', cells: { notify: 'allow' } });

    expect(errors(out)).toEqual(['agent.accept: agent "backup" did not request "notify"']);
  });
});
