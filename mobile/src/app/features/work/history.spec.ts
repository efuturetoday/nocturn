import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { AlertController } from '@ionic/angular/standalone';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { WorkItem, WorkRevision, WorkType } from '../../core/protocol/nocturn-protocol';
import { DEMO_TYPES } from '../../core/demo/data/work';
import { WorkService } from '../../core/services/work.service';
import { WorkHistory } from './history';

const recipe = DEMO_TYPES.find((t) => t.name === 'recipe') as WorkType;

const item = (data: Record<string, unknown>, more: Partial<WorkItem> = {}): WorkItem => ({
  id: 'w-1',
  title: 'Pancakes',
  type: 'recipe',
  data,
  attachments: [],
  created: '2026-11-29T06:00:00Z',
  updated: '2026-11-29T07:00:00Z',
  history: [],
  ...more,
});

const vegan = item({ ingredients: [{ text: 'oat milk' }], steps: ['mix'] });
const REVISIONS: WorkRevision[] = [
  {
    rev: 2,
    at: '2026-11-29T07:00:00Z',
    by: 'chat:c1',
    byLabel: 'Assistant',
    note: 'made it vegan',
    summary: 'Ingredients',
    current: true,
    changes: [{ field: 'data/ingredients', label: 'Ingredients', old: 'milk', new: 'oat milk' }],
    item: vegan,
  },
  {
    rev: 1,
    at: '2026-11-29T06:00:00Z',
    by: 'owner',
    byLabel: 'You',
    summary: 'Made',
    changes: [],
    item: item({ ingredients: [{ text: 'milk' }], steps: ['mix'] }),
  },
];

const revisions = signal<WorkRevision[] | null>(null);
const refusal = signal<string | null>(null);
const work = {
  error: refusal,
  revisions: vi.fn(() => revisions()),
  listRevisions: vi.fn(),
  restore: vi.fn(),
  type: vi.fn((name: string) => DEMO_TYPES.find((t) => t.name === name)),
};
let role = 'destructive';
const alerts = {
  create: vi.fn(async () => ({ present: vi.fn(async () => undefined), onDidDismiss: vi.fn(async () => ({ role })) })),
};

beforeEach(() => {
  revisions.set(REVISIONS);
  role = 'destructive';
  vi.clearAllMocks();
  TestBed.configureTestingModule({
    providers: [
      { provide: WorkService, useValue: work },
      { provide: AlertController, useValue: alerts },
    ],
  });
});

function render() {
  const f = TestBed.createComponent(WorkHistory);
  f.componentRef.setInput('item', vegan);
  f.componentRef.setInput('type', recipe);
  f.componentRef.setInput('ws', 'main');
  const restored: number[] = [];
  f.componentInstance.restored.subscribe((r) => restored.push(r));
  f.detectChanges();
  return { f, el: f.nativeElement as HTMLElement, restored };
}

describe('app-work-history', () => {
  it('asks for the revisions and lists them newest first: what changed, by whom, which is now', () => {
    const { el } = render();
    expect(work.listRevisions).toHaveBeenCalledWith('w-1');
    const rows = [...el.querySelectorAll('n-row')];
    expect(rows.map((r) => r.querySelector('.kind')?.textContent)).toEqual(['r2', 'r1']);
    expect(rows[0].textContent).toContain('Ingredients');
    expect(rows[0].textContent).toContain('Assistant');
    expect(rows[0].textContent).toContain('made it vegan');
    expect(rows[0].querySelector('n-led-cell')!.textContent).toContain('Now');
    expect(rows[1].querySelector('n-led-cell')).toBeNull();
  });

  it('waits for the daemon before it lists anything', () => {
    revisions.set(null);
    const { el } = render();
    expect(el.querySelector('n-row')).toBeNull();
    expect(el.querySelector('n-state')).not.toBeNull();
  });

  it('opens a version: its changes old and new, the item laid out by its type, and no restore for the current one', () => {
    const { f, el } = render();
    (el.querySelectorAll('n-row')[0] as HTMLElement).click();
    f.detectChanges();
    expect(el.querySelector('.change .old')!.textContent).toBe('milk');
    expect(el.querySelector('.change .new')!.textContent).toBe('oat milk');
    expect(el.querySelector('.then app-work-blocks .check')!.textContent).toContain('oat milk');
    expect(el.querySelector('.then')!.hasAttribute('inert')).toBe(true);
    expect(el.querySelector('button.restore')).toBeNull();
  });

  it('restores an earlier version after asking, and not when the question is declined', async () => {
    const { f, el, restored } = render();
    (el.querySelectorAll('n-row')[1] as HTMLElement).click();
    f.detectChanges();
    expect(el.querySelector('.then app-work-blocks .check')!.textContent).toContain('milk');

    role = 'cancel';
    el.querySelector<HTMLButtonElement>('button.restore')!.click();
    await vi.waitFor(() => expect(alerts.create).toHaveBeenCalledTimes(1));
    await Promise.resolve();
    expect(work.restore).not.toHaveBeenCalled();

    role = 'destructive';
    el.querySelector<HTMLButtonElement>('button.restore')!.click();
    await vi.waitFor(() => expect(work.restore).toHaveBeenCalledWith('w-1', 1));
    expect(restored).toEqual([1]);
  });

  it('lets go of Restore when the daemon refuses it', async () => {
    const { f, el } = render();
    role = 'destructive';
    (el.querySelectorAll('n-row')[1] as HTMLElement).click();
    f.detectChanges();
    el.querySelector<HTMLButtonElement>('button.restore')!.click();
    await vi.waitFor(() => expect(work.restore).toHaveBeenCalled());
    refusal.set('work.restore: no such revision');
    f.detectChanges();
    (el.querySelectorAll('n-row')[1] as HTMLElement).click();
    f.detectChanges();
    expect(el.querySelector<HTMLButtonElement>('button.restore')!.disabled).toBe(false);
    refusal.set(null);
  });
});
