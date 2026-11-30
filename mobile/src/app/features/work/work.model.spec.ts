import { describe, expect, it } from 'vitest';
import type { Widget, WorkItem, WorkType } from '../../core/protocol/nocturn-protocol';
import { DEMO_TYPES } from '../../core/demo/data/work';
import { cardOf, itemsOf, looseItems, tabOf, watchRows } from './work.model';

const NOW = Date.UTC(2026, 10, 29, 9, 0);
const recipeType = DEMO_TYPES.find((t) => t.name === 'recipe') as WorkType;

const item = (more: Partial<WorkItem>): WorkItem => ({
  id: 'w',
  title: 'x',
  type: 'task',
  attachments: [],
  created: new Date(NOW).toISOString(),
  updated: new Date(NOW).toISOString(),
  history: [],
  ...more,
});

const recipe = item({
  type: 'recipe',
  title: 'Shakshuka',
  data: {
    yield: '2 portions',
    totalTime: '35 min',
    ingredients: [{ text: '4 eggs' }, { text: 'Feta', done: true }],
    steps: ['Soften', 'Simmer'],
    url: 'https://example.com/s',
  },
  attachments: [{ ref: 'pic', mime: 'image/jpeg' }],
});

describe('work model', () => {
  it('makes a recipe’s card of its first picture and its facts', () => {
    expect(cardOf(recipe, recipeType)).toEqual({ image: 'pic', facts: ['35 min', '2 portions'] });
  });

  it('sorts the All view by status, what has a time soonest first', () => {
    const items = [
      item({ id: 'draft', type: 'draft', status: 'waiting', assignee: 'owner' }),
      item({ id: 'later', status: 'open', remindAt: new Date(NOW + 5 * 3600_000).toISOString() }),
      item({ id: 'soon', status: 'open', remindAt: new Date(NOW + 3600_000).toISOString() }),
      item({ id: 'done', status: 'done' }),
      item({ id: 'note', type: 'note' }),
    ];
    expect(itemsOf(items, 'waiting', NOW).map((i) => i.id)).toEqual(['draft']);
    expect(itemsOf(items, 'open', NOW).map((i) => i.id)).toEqual(['later', 'soon', 'note']);
    expect(itemsOf(items, 'upcoming', NOW).map((i) => i.id)).toEqual(['soon', 'later']);
    expect(itemsOf(items, 'done', NOW).map((i) => i.id)).toEqual(['done']);
  });

  it('keeps an item without a status open until it is closed', () => {
    const items = [
      item({ id: 'note', type: 'note' }),
      item({ id: 'recipe', type: 'recipe', collection: 'c-recipes' }),
      item({ id: 'closed', type: 'note', status: 'done' }),
    ];
    expect(itemsOf(items, 'open', NOW).map((i) => i.id)).toEqual(['note', 'recipe']);
    expect(itemsOf(items, 'done', NOW).map((i) => i.id)).toEqual(['closed']);
  });

  it('finds the loose items: open, in no collection, not waiting on the owner', () => {
    const items = [
      item({ id: 'note', type: 'note' }),
      item({ id: 'task', status: 'open' }),
      item({ id: 'listed', status: 'open', collection: 'c-shopping' }),
      item({ id: 'draft', type: 'draft', status: 'waiting', assignee: 'owner' }),
      item({ id: 'done', type: 'note', status: 'done' }),
      item({ id: 'dropped', status: 'dropped' }),
    ];
    expect(looseItems(items).map((i) => i.id)).toEqual(['note', 'task']);
  });

  it('reads a tab from a query parameter, and nothing from anything else', () => {
    expect(tabOf('open')).toBe('open');
    expect(tabOf('nonsense')).toBeUndefined();
    expect(tabOf(undefined)).toBeUndefined();
  });
});

describe('the watches that follow an item', () => {
  const watch = (more: Partial<Widget>): Widget => ({
    name: 'w',
    title: 'A watch',
    kind: 'watch',
    status: 'ok',
    item: 'w-parcel',
    spec: {},
    ...more,
  });

  it('end in REVIEW while their request waits, else say where they stand', () => {
    const rows = watchRows(
      [
        watch({ name: 'pickup', status: 'pending' }),
        watch({ name: 'tracking', lastRun: new Date(NOW - 60_000).toISOString() }),
        watch({ name: 'elsewhere', item: 'w-other', status: 'pending' }),
        { ...watch({ name: 'a-widget' }), kind: 'widget' },
      ],
      'w-parcel',
      NOW,
    );
    expect(rows.map((r) => [r.name, r.pending, r.cell.word, r.cell.state])).toEqual([
      ['pickup', true, 'waiting', 'ask'],
      ['tracking', false, 'on', 'allow'],
    ]);
    expect(rows[0].sub).toContain('accept');
    expect(rows[1].sub).toMatch(/^looked today \d\d:\d\d$/);
  });
});
