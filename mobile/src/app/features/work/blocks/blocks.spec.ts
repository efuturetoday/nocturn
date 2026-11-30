import { describe, expect, it } from 'vitest';
import type { WorkBlock, WorkItem, WorkType } from '../../../core/protocol/nocturn-protocol';
import { DEMO_TYPES } from '../../../core/demo/data/work';
import { filesOf } from './attachments-block';
import { checklistOf, withChecked } from './checklist-block';
import { lookup, stringsAt } from './data';
import { factsOf } from './facts-block';
import { imagesOf } from './images-block';
import { markdownOf } from './markdown-block';
import { WORK_BLOCKS } from './registry';

const NOW = Date.UTC(2026, 10, 29, 9, 0);
const recipeType = DEMO_TYPES.find((t) => t.name === 'recipe') as WorkType;
const taskType = DEMO_TYPES.find((t) => t.name === 'task') as WorkType;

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

/** The kinds of a layout that have something to show for it, by the registry alone. */
const shown = (it: WorkItem, type: WorkType) =>
  type.layout.filter((b) => WORK_BLOCKS[b.block].has(it, type, b)).map((b) => b.block);

describe('work blocks', () => {
  it('has a block for every kind a built-in type lays out', () => {
    for (const t of DEMO_TYPES) {
      for (const b of t.layout) expect(Object.hasOwn(WORK_BLOCKS, b.block), `${t.name}: ${b.block}`).toBe(true);
    }
  });

  it('reads data by JSON pointer', () => {
    expect(lookup(recipe.data, '/ingredients/1/text')).toBe('Feta');
    expect(lookup(recipe.data, '/nothing/0')).toBeUndefined();
    expect(stringsAt(recipe.data, '/url')).toEqual(['https://example.com/s']);
  });

  it('ticks one entry of a checklist and leaves the rest', () => {
    const next = withChecked(recipe.data, '/ingredients', 0, true);
    expect(checklistOf(next, '/ingredients')).toEqual([
      { text: '4 eggs', done: true },
      { text: 'Feta', done: true },
    ]);
    expect(checklistOf(recipe.data, '/ingredients')[0].done).toBe(false);
    expect(checklistOf({ list: ['salt'] }, '/list')).toEqual([{ text: 'salt', done: false }]);
  });

  it('draws a recipe from its layout: every block that has something', () => {
    expect(shown(recipe, recipeType)).toEqual(['images', 'facts', 'checklist', 'steps', 'links']);
    const facts = recipeType.layout.find((b) => b.block === 'facts')!;
    expect(factsOf(recipe, facts)).toEqual([
      { label: 'Time', value: '35 min' },
      { label: 'Yield', value: '2 portions' },
    ]);
  });

  it('draws a task from its layout: its body and its place', () => {
    const task = item({ body: 'Bring the letter', place: 'Hauptstraße 12' });
    expect(shown(task, taskType)).toEqual(['markdown', 'place']);
  });

  it('shows a picture once: in the images block, not again among the files', () => {
    const letter = item({
      attachments: [
        { ref: 'scan', mime: 'image/png' },
        { ref: 'doc', mime: 'application/pdf' },
      ],
    });
    const images: WorkBlock = { block: 'images' };
    expect(imagesOf(letter, images).map((a) => a.ref)).toEqual(['scan']);
    expect(filesOf(letter, taskType).map((a) => a.ref)).toEqual(['doc']);
    expect(filesOf(letter, undefined).map((a) => a.ref)).toEqual(['scan', 'doc']);
  });

  it('reads a markdown block at its path, or the body without one', () => {
    const it = item({ body: 'the body', data: { description: 'the dish' } });
    expect(markdownOf(it, { block: 'markdown' })).toBe('the body');
    expect(markdownOf(it, { block: 'markdown', path: '/description' })).toBe('the dish');
  });
});
