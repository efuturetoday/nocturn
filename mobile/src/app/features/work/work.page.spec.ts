import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { IonContent, IonModal, NavController } from '@ionic/angular/standalone';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { WorkCollection, WorkItem, WorkType } from '../../core/protocol/nocturn-protocol';
import { DEMO_TYPES } from '../../core/demo/data/work';
import { ConnectionService } from '../../core/services/connection.service';
import { WorkService, waitsOnOwner } from '../../core/services/work.service';
import { WorkspaceService } from '../../core/services/workspace.service';
import { LOOSE_SHOWN, WorkAllPage, WorkPage } from './work.page';
import { Navigator } from '../../core/navigation/navigator';

const NOW = '2026-11-29T06:00:00Z';
const item = (id: string, more: Partial<WorkItem> = {}): WorkItem => ({
  id,
  title: id,
  type: 'task',
  attachments: [],
  created: NOW,
  updated: NOW,
  history: [],
  ...more,
});

const items = signal<WorkItem[]>([]);
const collections = signal<WorkCollection[]>([]);
const work = {
  items,
  collections,
  loaded: signal(true),
  waiting: () => items().filter(waitsOnOwner),
  type: (name: string | undefined) => DEMO_TYPES.find((t) => t.name === name) as WorkType | undefined,
  typeOf: (it: WorkItem) => DEMO_TYPES.find((t) => t.name === it.type),
  update: vi.fn(),
};

beforeEach(() => {
  items.set([]);
  collections.set([]);
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: WorkService, useValue: work },
      { provide: WorkspaceService, useValue: { activeTitle: signal('Main'), active: signal('main') } },
      {
        provide: ConnectionService,
        useValue: { connected: signal(true), state: signal('connected'), currentUrl: signal('ws://homelab:8788/ws') },
      },
      { provide: NavController, useValue: {} },
    ],
  });
  // Ionic's content and modal need a browser's layout; the page's own markup is what is under test.
  TestBed.overrideComponent(WorkPage, { remove: { imports: [IonContent, IonModal] } });
  TestBed.overrideComponent(WorkAllPage, { remove: { imports: [IonContent] } });
});

function render() {
  const f = TestBed.createComponent(WorkPage);
  f.detectChanges();
  const el = f.nativeElement as HTMLElement;
  const names = () => [...el.querySelectorAll('n-row .name')].map((n) => n.textContent!.trim());
  return { f, el, names };
}

describe('the top level of Work', () => {
  it('shows an item without a status or a collection, and not one that is done', () => {
    items.set([
      item('A note', { type: 'note' }),
      item('A listed one', { status: 'open', collection: 'c-1' }),
      item('A done note', { type: 'note', status: 'done' }),
    ]);
    collections.set([{ id: 'c-1', name: 'Shopping list', type: 'task', view: 'list', open: 1 }]);
    const { names } = render();
    expect(names()).toContain('A note');
    expect(names()).not.toContain('A listed one');
    expect(names()).not.toContain('A done note');
  });

  it('shows the first few loose items and leads to all of them in All → Open', () => {
    items.set(Array.from({ length: LOOSE_SHOWN + 3 }, (_, i) => item(`Item ${i}`, { type: 'note' })));
    const { el, names } = render();
    expect(names().filter((n) => n.startsWith('Item '))).toHaveLength(LOOSE_SHOWN);
    const navigate = vi.spyOn(TestBed.inject(Navigator), 'open').mockResolvedValue(true);
    const all = [...el.querySelectorAll<HTMLElement>('n-row')].find((r) => r.textContent!.includes('Show all'));
    expect(all?.textContent).toContain(String(LOOSE_SHOWN + 3));
    all!.click();
    expect(navigate).toHaveBeenCalledWith(['/app/work/all'], { queryParams: { tab: 'open' } });
  });

  it('offers no Show all while every loose item fits', () => {
    items.set([item('A note', { type: 'note' })]);
    const { el } = render();
    expect(el.textContent).not.toContain('Show all');
  });
});

describe('All, Open', () => {
  it('holds an item without a status, and not one that is done', () => {
    items.set([item('A note', { type: 'note' }), item('A done note', { type: 'note', status: 'done' })]);
    const f = TestBed.createComponent(WorkAllPage);
    f.componentRef.setInput('tab', 'open');
    f.detectChanges();
    const el = f.nativeElement as HTMLElement;
    const tab = el.querySelector<HTMLElement>('[role=tab][aria-selected=true]')!;
    expect(tab.textContent).toContain('Open');
    const text = el.querySelector(`[id="${tab.getAttribute('aria-controls')}"]`)!.textContent!;
    expect(text).toContain('A note');
    expect(text).not.toContain('A done note');
  });
});
