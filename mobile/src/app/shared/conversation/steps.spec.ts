import { describe, expect, it } from 'vitest';
import type { ToolView } from '../../core/services/chat-view';
import { callName, layoutTurn, summarise, targetOf, type Segment } from './steps';

const tool = (over: Partial<ToolView> & Pick<ToolView, 'key' | 'tool'>): ToolView => ({
  running: false,
  depth: 0,
  ...over,
});

const CODE = tool({ key: 'l1', id: 1, tool: 'code_run', args: '{"language":"js"}', durationMs: 604 });
const READ = tool({
  key: 'l2',
  id: 2,
  parentId: 1,
  depth: 1,
  tool: 'http_read',
  args: '{"url":"https://api.github.com/repos/x/issues"}',
  durationMs: 476,
});
const WRITE = tool({
  key: 'l3',
  id: 3,
  tool: 'http_write',
  args: '{"url":"https://api.github.com/repos/x/issues","method":"POST"}',
  running: true,
  startedAt: 1000,
});

const shape = (segs: Segment[]): string[] =>
  segs.map((s) =>
    s.kind === 'text'
      ? `text:${s.text.trim()}`
      : s.kind === 'block'
        ? `block:${s.block.kind}`
        : `${s.line.state}:${s.line.text}`,
  );

const CHART = { kind: 'chart' as const, title: 'Rain', body: '{"mark":"bar"}' };

describe('layoutTurn', () => {
  it('draws a call that only showed something as its block, without a line', () => {
    const show = tool({ key: 'l5', id: 5, tool: 'show_chart', durationMs: 2, blocks: [CHART] });
    const segs = layoutTurn({ content: 'Wetter in May.', tools: [show] }, new Map([['l5', 0]]), new Set());
    expect(shape(segs)).toEqual(['block:chart', 'text:Wetter in May.']);
  });

  it('puts what a nested call showed right after its script’s line', () => {
    const shown = tool({
      key: 'l6',
      id: 6,
      parentId: 1,
      depth: 1,
      tool: 'show_table',
      blocks: [{ kind: 'table', body: '{}' }],
    });
    const segs = layoutTurn({ content: 'Done.', tools: [CODE, shown, WRITE] }, new Map(), new Set());
    expect(shape(segs)).toEqual([
      'ok:ran a script · show_table',
      'block:table',
      'run:http_write api.github.com',
      'text:Done.',
    ]);
  });

  it('keeps a show call that failed a failed line, so its reason is there to read', () => {
    const failed = tool({ key: 'l7', id: 7, tool: 'show_chart', err: 'spec: needs a view' });
    expect(shape(layoutTurn({ content: '', tools: [failed] }, new Map(), new Set()))).toEqual([
      'failed:show_chart failed: spec: needs a view',
    ]);
  });

  it('puts a reloaded turn’s steps before its text, nested calls folded into their line', () => {
    const segs = layoutTurn({ content: 'Done.', tools: [CODE, READ] }, new Map(), new Set());
    expect(shape(segs)).toEqual(['ok:ran a script · read api.github.com', 'text:Done.']);
    const line = segs[0].kind === 'line' ? segs[0].line : null;
    expect(line?.tools.map((t) => t.key)).toEqual(['l1', 'l2']);
    expect(line?.durationMs).toBe(604); // the top-level call's time, which includes the nested one
  });

  it('puts a step where it started in the text, and the parked one as WAIT naming the call', () => {
    const content = 'Nine open issues.\n\nThat is a write, so it is not mine to make:';
    const offsets = new Map([
      ['l1', 0],
      ['l3', content.length],
    ]);
    const segs = layoutTurn({ content, tools: [CODE, READ, WRITE] }, offsets, new Set([3]));
    expect(shape(segs)).toEqual([
      'ok:ran a script · read api.github.com',
      'text:Nine open issues.\n\nThat is a write, so it is not mine to make:',
      'wait:waiting for you: http_write api.github.com',
    ]);
    const wait = segs[2].kind === 'line' ? segs[2].line : null;
    expect(wait?.frame).toBe(3);
  });

  it('carries on with the text after the step once the turn resumes', () => {
    const before = 'not mine to make:';
    const content = before + '\n\nFiled as **#118**.';
    const done = { ...WRITE, running: false, durationMs: 508 };
    const segs = layoutTurn({ content, tools: [done] }, new Map([['l3', before.length]]), new Set());
    expect(shape(segs)).toEqual(['text:not mine to make:', 'ok:wrote to api.github.com', 'text:Filed as **#118**.']);
    // The text before the step keeps its key as the turn grows, so the page does not rebuild it.
    expect(segs[0].key).toBe('t0');
  });

  it('marks a denied call as DENIED and another failure as failed', () => {
    const denied = { ...WRITE, running: false, err: 'denied by the human' };
    const failed = tool({
      key: 'l4',
      id: 4,
      tool: 'http_read',
      args: '{"url":"https://a.example"}',
      err: 'timeout\nmore',
    });
    const segs = layoutTurn({ content: '', tools: [denied, failed] }, new Map(), new Set());
    expect(shape(segs)).toEqual([
      'denied:denied: http_write api.github.com',
      'failed:http_read a.example failed: timeout',
    ]);
  });

  it('shows a running call on a line of its own with its start time', () => {
    const segs = layoutTurn({ content: '', tools: [CODE, WRITE] }, new Map(), new Set());
    expect(shape(segs)).toEqual(['ok:ran a script', 'run:http_write api.github.com']);
    expect(segs[1].kind === 'line' && segs[1].line.startedAt).toBe(1000);
  });

  it('groups finished steps between the same two pieces of text into one line', () => {
    const a = tool({ key: 'a', id: 1, tool: 'http_read', args: '{"url":"https://immich.app/x"}', durationMs: 1000 });
    const b = tool({ key: 'b', id: 2, tool: 'http_read', args: '{"url":"https://github.com/y"}', durationMs: 3200 });
    const segs = layoutTurn({ content: 'Ok.', tools: [a, b] }, new Map(), new Set());
    expect(shape(segs)).toEqual(['ok:read immich.app, github.com', 'text:Ok.']);
    expect(segs[0].kind === 'line' && segs[0].line.durationMs).toBe(4200);
  });
});

describe('the sentences', () => {
  it('names a server’s tool as server / tool and keeps identifiers as typed', () => {
    expect(callName(tool({ key: 'x', tool: 'mcp/opnsense/unbound_add', args: '{"host":"photos"}' }))).toBe(
      'opnsense / unbound_add photos',
    );
    expect(summarise([tool({ key: 'x', tool: 'builtin/memory_write', args: '{"path":"drafts/a.md"}' })])).toBe(
      'saved drafts/a.md',
    );
  });

  it('finds the target of a call', () => {
    expect(targetOf('{"url":"https://api.github.com/a?b=c"}')).toBe('api.github.com');
    expect(targetOf('{"path":"drafts/x.md"}')).toBe('drafts/x.md');
    expect(targetOf('{"language":"js"}')).toBe('');
    expect(targetOf('not json')).toBe('not json');
  });
});
