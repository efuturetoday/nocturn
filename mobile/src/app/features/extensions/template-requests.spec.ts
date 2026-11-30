import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { LibraryCatalog, TemplateRequest, WidgetTemplate } from '../../core/protocol/nocturn-protocol';
import { ConnectionService } from '../../core/services/connection.service';
import { LibraryService } from '../../core/services/library.service';
import { WidgetService } from '../../core/services/widget.service';
import { TemplateRequestsSection } from './template-requests';
import { argWords, everyWords, templateLines } from './template-requests.model';

const CHEAPEST: TemplateRequest = {
  plugin: 'fuel-prices',
  id: 'cheapest',
  title: 'Cheapest fuel',
  holder: 'widget:fuel-prices/cheapest',
  hash: 'a1b2c3d4e5f60718',
  calls: [
    { tool: 'fuel-prices_stations', args: '{"fuel":"diesel","place":"{{places}}"}' },
    { tool: 'fuel-prices_stations', args: '{"fuel":"e5","place":"{{places}}"}' },
  ],
  params: { fuel: 'diesel, e5', place: "the household's places" },
  everySeconds: 900,
  runs: 'background',
  places: ['chat', 'pinned'],
  hosts: ['creativecommons.tankerkoenig.de'],
  uses: ['http_read'],
  accepted: false,
};

describe('a template request in words', () => {
  it('says how often, where, what and how far', () => {
    const l = templateLines(CHEAPEST);
    expect(l.refresh).toBe('Every 15 min, in the background');
    expect(l.places).toBe('In a chat, on Home');
    expect(l.calls[0]).toEqual({
      tool: 'fuel-prices_stations',
      args: 'fuel diesel · place any of your places',
      how: 'its refreshes call it, with nobody asked',
    });
    expect(l.reach).toBe('Its code reaches creativecommons.tankerkoenig.de through http_read');
  });

  it('names the interval and a free parameter as a person would', () => {
    expect(everyWords(120)).toBe('every 2 min');
    expect(everyWords(3600)).toBe('every hour');
    expect(argWords('{"parcel":"{{param.number}}"}')).toBe('parcel any number');
    expect(templateLines({ ...CHEAPEST, runs: 'watched', everySeconds: 120 }).refresh).toBe(
      'Every 2 min, only while on screen',
    );
  });
});

const catalog = signal<LibraryCatalog | null>(null);
const templates = signal<WidgetTemplate[]>([]);
const widgets = { templates, acceptTemplate: vi.fn(), revokeTemplate: vi.fn() };

beforeEach(() => {
  catalog.set({
    type: 'library.catalog',
    version: '1',
    entries: [{ id: 'fuel-prices', title: 'Fuel', description: '', carries: ['plugin'], templates: [CHEAPEST] }],
  });
  templates.set([]);
  widgets.acceptTemplate.mockClear();
  TestBed.configureTestingModule({
    providers: [
      { provide: LibraryService, useValue: { catalog } },
      { provide: WidgetService, useValue: widgets },
      { provide: ConnectionService, useValue: { connected: signal(true) } },
    ],
  });
});

function render() {
  const f = TestBed.createComponent(TemplateRequestsSection);
  f.componentRef.setInput('id', 'fuel-prices');
  f.detectChanges();
  const el = f.nativeElement as HTMLElement;
  return { f, el, text: () => el.textContent!.replace(/\s+/g, ' ') };
}

describe('the templates on an extension page', () => {
  it('are part of the install review, accepted with the install', () => {
    const { text, el } = render();
    expect(text()).toContain('Its widgets will be allowed');
    expect(text()).toContain('Installing accepts these once');
    expect(text()).toContain('place any of your places');
    expect(el.querySelector('button')).toBeNull();
  });

  it('once installed, says whether each is accepted and accepts one exactly as shown', () => {
    templates.set([{ plugin: 'fuel-prices', id: 'cheapest', title: 'Cheapest fuel', view: 'stat', request: CHEAPEST }]);
    const { text, el } = render();
    expect(text()).toContain('waiting');
    const accept = [...el.querySelectorAll('button')].find((b) => b.textContent!.trim() === 'Accept')!;
    accept.click();
    expect(widgets.acceptTemplate).toHaveBeenCalledWith('fuel-prices', 'cheapest', 'a1b2c3d4e5f60718');
  });
});
