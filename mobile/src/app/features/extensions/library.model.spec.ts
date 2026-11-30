import { describe, expect, it } from 'vitest';
import type { LibraryCategory, LibraryEntry, TemplateRequest } from '../../core/protocol/nocturn-protocol';
import {
  bringsWords,
  kindOf,
  featuredOf,
  needsOf,
  pitchOf,
  previewsOf,
  searchLibrary,
  shelvesOf,
  versionWords,
} from './library.model';

const CATS: LibraryCategory[] = [
  { id: 'everyday', label: 'Everyday' },
  { id: 'home', label: 'Home' },
  { id: 'money', label: 'Money' },
];

const entry = (id: string, over: Partial<LibraryEntry> = {}): LibraryEntry => ({
  id,
  title: id[0].toUpperCase() + id.slice(1),
  description: `${id}. More words.`,
  carries: ['skill'],
  ...over,
});

const request = (id: string, preview?: TemplateRequest['preview']): TemplateRequest => ({
  plugin: 'fuel',
  id,
  title: id,
  holder: `widget:fuel/${id}`,
  hash: 'h',
  calls: [],
  params: {},
  everySeconds: 900,
  runs: 'background',
  places: ['pinned'],
  hosts: [],
  uses: [],
  accepted: false,
  preview,
});

describe('the shelves', () => {
  it('stand in the daemon’s order, featured first then by title, empty ones left out, the unknown under More', () => {
    const shelves = shelvesOf(CATS, [
      entry('zebra', { category: 'everyday' }),
      entry('apple', { category: 'everyday' }),
      entry('star', { category: 'everyday', featured: true }),
      entry('bank', { category: 'money' }),
      entry('stray', { category: 'garden' }),
      entry('none'),
    ]);
    expect(shelves.map((s) => s.label)).toEqual(['Everyday', 'Money', 'More']);
    expect(shelves[0].entries.map((e) => e.id)).toEqual(['star', 'apple', 'zebra']);
    expect(shelves[2].entries.map((e) => e.id)).toEqual(['none', 'stray']);
  });

  it('feature three at most, in the catalog’s order', () => {
    const all = ['a', 'b', 'c', 'd'].map((id) => entry(id, { featured: true }));
    expect(featuredOf(all).map((e) => e.id)).toEqual(['a', 'b', 'c']);
  });
});

describe('the search', () => {
  const all = [
    entry('gmail', { category: 'everyday', carries: ['plugin', 'skill'], pitch: 'Your mail, read.' }),
    entry('github', { category: 'home', carries: ['mcp'], publisher: 'GitHub' }),
    entry('proofread', { category: 'everyday' }),
  ];
  it('finds words in the title, pitch or publisher, and filters by what an entry is', () => {
    expect(searchLibrary(all, 'mail', 'all', null).map((e) => e.id)).toEqual(['gmail']);
    expect(searchLibrary(all, 'github', 'all', null).map((e) => e.id)).toEqual(['github']);
    // By what it is first: Gmail is a plugin that brings a skill, not a skill.
    expect(searchLibrary(all, '', 'skill', null).map((e) => e.id)).toEqual(['proofread']);
    expect(searchLibrary(all, '', 'plugin', null).map((e) => e.id)).toEqual(['gmail']);
    expect(searchLibrary(all, '', 'mcp', null).map((e) => e.id)).toEqual(['github']);
  });
  it('keeps to the shelf chosen', () => {
    expect(searchLibrary(all, '', 'all', 'everyday', CATS).map((e) => e.id)).toEqual(['gmail', 'proofread']);
  });
});

describe('a card', () => {
  it('says one line of what it does: the pitch, else the first sentence', () => {
    expect(pitchOf(entry('x', { pitch: 'Pitched.' }))).toBe('Pitched.');
    expect(pitchOf(entry('x', { description: 'First one. Second one.' }))).toBe('First one.');
  });

  it('says what it is first, then what it brings', () => {
    expect(kindOf(entry('s'))).toBe('skill');
    expect(kindOf(entry('g', { carries: ['plugin', 'skill'] }))).toBe('plugin');
    expect(kindOf(entry('m', { carries: ['mcp'] }))).toBe('mcp');
    expect(bringsWords(entry('s'))).toBe('Instructions only');
    expect(bringsWords(entry('m', { carries: ['mcp'], tools: ['a', 'b'] }))).toBe('2 tools');
    expect(bringsWords(entry('m', { carries: ['mcp'] }))).toBe('Tools once connected');
    expect(bringsWords(entry('p', { carries: ['plugin'], tools: ['a'], templates: [request('t')] }))).toBe(
      '1 widget · 1 tool',
    );
    expect(bringsWords(entry('g', { carries: ['plugin', 'skill'], tools: ['a', 'b', 'c'] }))).toBe(
      '3 tools · instructions',
    );
  });

  it('draws a template’s preview as a block of its view, at its kind’s own size; none without one', () => {
    const e = entry('fuel', {
      carries: ['plugin'],
      templates: [request('none'), request('cheapest', { view: 'stat', model: { value: 1.699, unit: '€' } })],
    });
    const [p] = previewsOf(e);
    expect(previewsOf(e)).toHaveLength(1);
    expect(p.id).toBe('cheapest');
    expect(p.block).toEqual({ kind: 'stat', title: 'cheapest', body: JSON.stringify({ value: 1.699, unit: '€' }) });
    expect(p.size).toBe('small');
  });
});

describe('the product page', () => {
  it('says what you need: settings, a key, a sign-in, the household’s fields', () => {
    const needs = needsOf(
      entry('fuel', {
        carries: ['plugin'],
        settings: [{ name: 'radius', type: 'number', label: 'Search radius', example: '5' }],
        secrets: [{ name: 'apikey', label: 'Tankerkönig API key', host: 'creativecommons.tankerkoenig.de' }],
        profile: ['places'],
      }),
    );
    expect(needs.map((n) => n.what)).toEqual(['Search radius', 'Tankerkönig API key', 'Your places (home, work …)']);
    expect(needs[1].how).toContain('creativecommons.tankerkoenig.de');
    const server = needsOf(entry('github', { title: 'GitHub', carries: ['mcp'], scopes: ['repo'] }));
    expect(server).toEqual([{ what: 'A sign-in to GitHub', how: 'asks for repo' }]);
    expect(needsOf(entry('proofread'))).toEqual([]);
  });

  it('says its version and revision', () => {
    expect(versionWords(entry('x', { version: '2', serial: 3 }))).toBe('v2 · revision 3');
    expect(versionWords(entry('x'))).toBe('—');
  });
});
