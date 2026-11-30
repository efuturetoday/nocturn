import { describe, expect, it } from 'vitest';
import type { WorkItem, WorkList } from '../protocol/nocturn-protocol';
import { NO_WORK, reduceFiles, reduceRevisions, reduceWork, waitsOnOwner } from './work.service';

const item = (id: string, more: Partial<WorkItem> = {}): WorkItem => ({
  id,
  title: id,
  type: 'task',
  status: 'open',
  assignee: 'owner',
  attachments: [],
  created: '2026-11-29T06:00:00Z',
  updated: '2026-11-29T06:00:00Z',
  history: [],
  ...more,
});

const list: WorkList = {
  type: 'work.list',
  ws: 'main',
  items: [item('a'), item('b', { status: 'waiting', type: 'draft' })],
  collections: [{ id: 'c-1', name: 'Recipes', type: 'recipe', view: 'cards', open: 2 }],
  types: [{ name: 'task', label: 'Task', short: 'task', workflow: true, layout: [{ block: 'markdown' }] }],
  defaultType: 'task',
};

describe('reduceWork', () => {
  it('takes a list whole, for the workspace shown', () => {
    const s = reduceWork(NO_WORK, list, 'main');
    expect(s.loaded).toBe(true);
    expect(s.items.map((i) => i.id)).toEqual(['a', 'b']);
    expect(s.collections[0].name).toBe('Recipes');
    expect(reduceWork(NO_WORK, { ...list, ws: 'other' }, 'main')).toBe(NO_WORK);
  });

  it('puts a changed item in place and a new one on top', () => {
    const s = reduceWork(NO_WORK, list, 'main');
    const changed = reduceWork(s, { type: 'work.item', ws: 'main', item: item('a', { status: 'done' }) }, 'main');
    expect(changed.items.map((i) => [i.id, i.status])).toEqual([
      ['a', 'done'],
      ['b', 'waiting'],
    ]);
    const made = reduceWork(
      changed,
      { type: 'work.acted', ws: 'main', id: 'r', made: [item('n1'), item('n2')] },
      'main',
    );
    expect(made.items.map((i) => i.id)).toEqual(['n2', 'n1', 'a', 'b']);
  });

  it('counts what waits on the owner: the drawer’s count', () => {
    const s = reduceWork(NO_WORK, list, 'main');
    expect(s.items.filter(waitsOnOwner).map((i) => i.id)).toEqual(['b']);
    expect(waitsOnOwner(item('q', { status: 'waiting', assignee: 'agent:mail' }))).toBe(false);
  });
});

describe('reduceRevisions', () => {
  it('takes the revisions the daemon listed for the workspace shown, and nothing else', () => {
    const e = {
      type: 'work.revisions' as const,
      ws: 'main',
      id: 'a',
      revisions: [
        { rev: 1, at: '2026-11-29T06:00:00Z', byLabel: 'You', summary: 'Made', changes: [], item: item('a') },
      ],
    };
    const s = reduceRevisions(null, e, 'main');
    expect(s).toEqual({ ws: 'main', id: 'a', list: e.revisions });
    expect(reduceRevisions(s, { ...e, ws: 'other' }, 'main')).toBe(s);
    expect(reduceRevisions(s, list, 'main')).toBe(s);
  });
});

describe('reduceFiles', () => {
  it('takes what the daemon said of a draft’s files for the workspace shown, and nothing else', () => {
    const e = {
      type: 'work.files' as const,
      ws: 'main',
      id: 'a',
      files: [{ name: 'rechnung.pdf', mime: 'application/pdf', size: 48_213 }],
    };
    const s = reduceFiles(null, e, 'main');
    expect(s).toEqual({ ws: 'main', id: 'a', files: e.files });
    expect(reduceFiles(s, { ...e, ws: 'other' }, 'main')).toBe(s);
    expect(reduceFiles(s, list, 'main')).toBe(s);
  });
});
