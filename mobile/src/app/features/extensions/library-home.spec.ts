import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { LibraryCatalog } from '../../core/protocol/nocturn-protocol';
import { LibraryService } from '../../core/services/library.service';
import { LibraryHome } from './library-home';

const CATALOG: LibraryCatalog = {
  type: 'library.catalog',
  version: '1',
  categories: [
    { id: 'everyday', label: 'Everyday' },
    { id: 'home', label: 'Home' },
    { id: 'developer', label: 'Developer' },
  ],
  entries: [
    {
      id: 'fuel-prices',
      title: 'Fuel prices',
      description: 'Fuel near home.',
      carries: ['plugin'],
      category: 'everyday',
      featured: true,
      pitch: 'The cheapest fuel near home.',
      signed: true,
      tools: ['fuel-prices_stations'],
    },
    {
      id: 'proofread',
      title: 'Proofread',
      description: 'Tighter text.',
      carries: ['skill'],
      category: 'everyday',
      example: 'Proofread this.',
      signed: true,
    },
    { id: 'github', title: 'GitHub', description: 'Code.', carries: ['mcp'], category: 'developer', signed: true },
  ],
};

beforeEach(() => {
  TestBed.configureTestingModule({
    providers: [
      {
        provide: LibraryService,
        useValue: {
          catalog: signal(CATALOG),
          unavailable: signal(null),
          loading: signal(false),
          version: signal('1'),
          refresh: vi.fn(),
        },
      },
    ],
  });
});

function render() {
  const f = TestBed.createComponent(LibraryHome);
  f.componentRef.setInput('installed', [{ id: 'github', title: 'GitHub', kinds: ['mcp'] }]);
  f.detectChanges();
  const el = f.nativeElement as HTMLElement;
  const heads = () => [...el.querySelectorAll('n-section-head .label')].map((h) => h.textContent!.trim());
  const cards = () => [...el.querySelectorAll('app-library-card .title')].map((t) => t.textContent!.trim());
  const chip = (label: string) =>
    [...el.querySelectorAll<HTMLButtonElement>('.chip')].find((c) => c.textContent!.trim() === label)!;
  const search = (q: string) => {
    const input = el.querySelector<HTMLInputElement>('n-search input')!;
    input.value = q;
    input.dispatchEvent(new Event('input'));
    f.detectChanges();
  };
  return { f, el, heads, cards, chip, search };
}

describe('the Library home', () => {
  it('has a search, the shelves as chips, a Featured shelf and a shelf per category in the daemon’s order', () => {
    const { el, heads, cards } = render();
    expect(el.querySelector('n-search')).not.toBeNull();
    expect([...el.querySelectorAll('.chip')].map((c) => c.textContent!.trim())).toEqual([
      'All',
      'Everyday',
      'Developer',
    ]);
    expect(heads()).toEqual(['Featured', 'Everyday', 'Developer']);
    expect(cards()).toEqual(['Fuel prices', 'Fuel prices', 'Proofread', 'GitHub']);
    // What an entry is stands in view from the start, with the question that explains it.
    const kinds = [...el.querySelectorAll<HTMLButtonElement>('n-select button')];
    expect(kinds.map((k) => k.textContent!.trim())).toEqual(['All', 'Skills', 'Plugins', 'MCP servers']);
    expect(el.querySelector('.meaning .ask')?.textContent).toContain('What is a skill');
  });

  it('says on a card what it is first, then what it brings, whether it is signed, and that it is installed', () => {
    const { el } = render();
    const github = [...el.querySelectorAll('app-library-card')].find((c) => c.textContent!.includes('GitHub'))!;
    expect(github.querySelector('.top app-kind-label')?.textContent).toBe('MCP server');
    expect(github.querySelector('.brings')?.textContent).toBe('Tools once connected');
    expect(github.querySelector('.signed')?.textContent).toBe('Signed');
    expect(github.querySelector('.have')?.textContent).toContain('Installed');
    const proofread = [...el.querySelectorAll('app-library-card')].find((c) => c.textContent!.includes('Proofread'))!;
    expect(proofread.querySelector('.top app-kind-label')?.textContent).toBe('Skill');
    expect(proofread.querySelector('.example')?.textContent).toBe('Proofread this.');
    expect(proofread.querySelector('.have')).toBeNull();
  });

  it('shows one shelf whole when its chip is chosen, and the home again when it is chosen twice', () => {
    const { f, heads, cards, chip } = render();
    chip('Everyday').click();
    f.detectChanges();
    expect(heads()).toEqual(['Everyday']);
    expect(cards()).toEqual(['Fuel prices', 'Proofread']);
    chip('Everyday').click();
    f.detectChanges();
    expect(heads()[0]).toBe('Featured');
  });

  it('narrows every shelf to the kind chosen, says what that kind is, and drops the empty shelves', () => {
    const { f, el, heads, cards } = render();
    const kinds = [...el.querySelectorAll<HTMLButtonElement>('n-select button')];
    kinds[1].click();
    f.detectChanges();
    expect(heads()).toEqual(['Everyday']);
    expect(cards()).toEqual(['Proofread']);
    expect(el.querySelector('.meaning')?.textContent).toContain('Instructions the assistant follows');
    expect([...el.querySelectorAll('.chip')].map((c) => c.textContent!.trim())).toEqual(['All', 'Everyday']);
  });

  it('searches within the kind chosen', () => {
    const { f, el, cards, search } = render();
    search('o');
    expect(cards()).toEqual(['Fuel prices', 'GitHub', 'Proofread']);
    [...el.querySelectorAll<HTMLButtonElement>('n-select button')][3].click();
    f.detectChanges();
    expect(cards()).toEqual(['GitHub']);
  });

  it('keeps a shelf chosen only while it holds something of the kind chosen', () => {
    const { f, el, heads, chip } = render();
    chip('Developer').click();
    f.detectChanges();
    expect(heads()).toEqual(['Developer']);
    [...el.querySelectorAll<HTMLButtonElement>('n-select button')][1].click();
    f.detectChanges();
    expect(heads()).toEqual(['Everyday']);
  });

  it('opens the entry a card names', () => {
    const { f, el } = render();
    let opened = '';
    f.componentInstance.open.subscribe((id: string) => (opened = id));
    el.querySelector<HTMLButtonElement>('app-library-card .card')!.click();
    expect(opened).toBe('fuel-prices');
  });
});
