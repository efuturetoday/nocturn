import { TestBed } from '@angular/core/testing';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import type { Block } from '../../core/protocol/nocturn-protocol';
import { ThemeService } from '../../core/theme/theme.service';
import { BlockComponent } from './block';
import { BLOCK_ASK } from './ask';
import { BLOCK_KINDS } from './registry';
import { signal } from '@angular/core';

function render(
  block: Block,
  versions: readonly Block[] = [],
): { el: HTMLElement; cmp: BlockComponent; detect: () => void } {
  const f = TestBed.createComponent(BlockComponent);
  f.componentRef.setInput('block', block);
  f.componentRef.setInput('versions', versions);
  f.detectChanges();
  return { el: f.nativeElement as HTMLElement, cmp: f.componentInstance, detect: () => f.detectChanges() };
}

const TABLE: Block = {
  kind: 'table',
  title: 'Rain in May',
  body: JSON.stringify({
    columns: ['city', 'mm'],
    rows: [
      ['Lisbon', 12],
      ['<img src=x onerror="parent.pwned=1">', 3],
    ],
  }),
};

describe('app-block', () => {
  // The frame's fonts are read from the app's files, which a spec has none of.
  beforeAll(() => vi.stubGlobal('fetch', () => Promise.reject(new Error('no files here'))));

  it('names its kind and title in the cap line, with Source, More and Full', () => {
    const { el } = render(TABLE);
    expect(el.querySelector('.head .kind')!.textContent!.trim()).toBe('Table');
    expect(el.querySelector('.head .title')!.textContent!.trim()).toBe('Rain in May');
    expect([...el.querySelectorAll('.head .key')].map((k) => k.textContent!.trim())).toEqual([
      'Source',
      'More',
      'Full',
    ]);
  });

  it('draws each kind with its own renderer from the registry, and knows none itself', () => {
    expect(Object.keys(BLOCK_KINDS)).toEqual([
      'chart',
      'table',
      'diagram',
      'html',
      'stat',
      'list',
      'countdown',
      'status',
    ]);
    const { el } = render(TABLE);
    expect(el.querySelector('app-table-view')).not.toBeNull();
    const unknown = render({ kind: 'map', body: '{}' }).el;
    expect(unknown.querySelector('app-block-problem')!.textContent).toContain('cannot draw a block of this kind');
    expect(unknown.querySelector('.head .kind')!.textContent!.trim()).toBe('map');
  });

  it('draws a table’s cells as text: a cell holding markup stays markup on the screen', () => {
    const { el } = render(TABLE);
    const cells = [...el.querySelectorAll('tbody td')].map((td) => td.textContent);
    expect(cells).toEqual(['Lisbon', '12', '<img src=x onerror="parent.pwned=1">', '3']);
    expect(el.querySelector('tbody img')).toBeNull();
    expect(el.querySelector('td.num')!.textContent).toBe('12');
    expect(el.querySelector('.count')!.textContent).toContain('2 rows');
  });

  it('shows what the model wrote instead of the picture, as text', () => {
    const { el, detect } = render({ kind: 'html', body: '<b id=bold>x</b>' });
    (el.querySelector('.head .key') as HTMLButtonElement).click();
    detect();
    expect(el.querySelector('pre.source')!.textContent).toBe('<b id=bold>x</b>');
    expect(el.querySelector('#bold')).toBeNull();
    expect(el.querySelector('n-sandbox-frame')).toBeNull();
  });

  it('says why a table cannot be drawn instead of drawing it', () => {
    const { el } = render({ kind: 'table', body: '{"rows":[]}' });
    expect(el.querySelector('app-block-problem')!.textContent).toContain('Could not draw this table');
    expect(el.querySelector('table')).toBeNull();
  });

  it('draws a page in the sandboxed frame, never in the app’s own DOM', async () => {
    const { el } = render({
      kind: 'html',
      title: 'Calc',
      body: '<button id=b>go</button><script>document.title="x"</script>',
    });
    await new Promise((r) => setTimeout(r, 10));
    const frame = el.querySelector('n-sandbox-frame iframe') as HTMLIFrameElement;
    expect(frame.getAttribute('sandbox')).toBe('');
    expect(el.querySelector('#b')).toBeNull();
  });

  it('runs a page only once Run is tapped, and keeps it running wherever it is shown again', async () => {
    const page: Block = { id: 'loop01', kind: 'html', title: 'Loop', body: '<script>for(;;){}</script>' };
    const settle = (): Promise<void> => new Promise((r) => setTimeout(r, 10));
    const first = render(page);
    await settle();
    const sandbox = (el: HTMLElement): string | null =>
      el.querySelector('n-sandbox-frame iframe')!.getAttribute('sandbox');
    expect(sandbox(first.el)).toBe('');
    const run = first.el.querySelector('app-html-view .run .key') as HTMLButtonElement;
    expect(run.textContent!.trim()).toBe('Run');
    run.click();
    first.detect();
    await settle();
    expect(sandbox(first.el)).toBe('allow-scripts');
    expect(first.el.querySelector('app-html-view .run')).toBeNull();

    const again = render(page);
    await settle();
    expect(sandbox(again.el)).toBe('allow-scripts');
    const other = render({ ...page, id: 'loop02', body: '<script>for(;;){} </script>' });
    await settle();
    expect(sandbox(other.el)).toBe('');
  });

  it('puts the title on a line of its own, whole, above the kind and the keys', () => {
    const { el } = render({ ...TABLE, title: 'A title long enough that it would never fit beside three keys' });
    const head = el.querySelector('.head')!;
    expect(head.firstElementChild!.classList).toContain('title');
    expect(head.querySelector('.bar .kind')!.textContent!.trim()).toBe('Table');
  });

  it('draws its renderer anew when the page’s colours change', () => {
    const f = TestBed.createComponent(BlockComponent);
    f.componentRef.setInput('block', TABLE);
    f.detectChanges();
    const before = f.nativeElement.querySelector('app-table-view');
    const theme = TestBed.inject(ThemeService) as unknown as { _palette: { update(fn: (n: number) => number): void } };
    theme._palette.update((n) => n + 1);
    f.detectChanges();
    const after = f.nativeElement.querySelector('app-table-view');
    expect(after).not.toBeNull();
    expect(after).not.toBe(before);
  });

  it('bare, is the drawing alone; a finger held on it opens it full screen', () => {
    const f = TestBed.createComponent(BlockComponent);
    f.componentRef.setInput('block', TABLE);
    f.componentRef.setInput('chrome', 'none');
    f.detectChanges();
    const el = f.nativeElement as HTMLElement;
    expect(el.querySelector('.head')).toBeNull();
    expect(el.classList).toContain('bare');
    expect(el.querySelector('.bare app-table-view')).not.toBeNull();
    const cmp = f.componentInstance as unknown as { fullOpen(): boolean };
    expect(cmp.fullOpen()).toBe(false);
    el.querySelector('.bare')!.dispatchEvent(new Event('contextmenu', { bubbles: true, cancelable: true }));
    expect(cmp.fullOpen()).toBe(true);
  });

  it('offers what its renderer saves as, then the source', () => {
    const texts = (b: Block): string[] =>
      render(b)
        .cmp.saveOptions()
        .map((o) => o.text);
    expect(texts(TABLE)).toEqual(['Download CSV', 'Copy as CSV', 'Copy source']);
    expect(texts({ kind: 'html', body: '<p>x</p>' })).toEqual(['Download HTML', 'Copy source']);
    expect(texts({ kind: 'map', body: '{}' })).toEqual(['Copy source']);
  });

  it('offers to ask for a change where a composer takes it, naming the block', () => {
    const asked: string[] = [];
    const canAsk = signal(true);
    TestBed.configureTestingModule({
      providers: [{ provide: BLOCK_ASK, useValue: { canAsk, ask: (t: string) => asked.push(t) } }],
    });
    const { cmp } = render(TABLE);
    const options = cmp.menuOptions();
    expect(options.map((o) => o.text)).toEqual(['Ask to change…', 'Download CSV', 'Copy as CSV', 'Copy source']);
    options[0].handler();
    expect(asked).toEqual(['Change Rain in May: ']);
    canAsk.set(false);
    expect(cmp.menuOptions()[0].text).toBe('Download CSV');
  });

  it('offers no change where nothing takes one', () => {
    expect(render(TABLE).cmp.menuOptions()[0].text).toBe('Download CSV');
  });
});

describe('app-block with versions', () => {
  const v1: Block = { ...TABLE, id: 'aaaaaa', title: 'Rain' };
  const v2: Block = { id: 'bbbbbb', kind: 'html', title: 'Rain, as a page', body: '<p>x</p>', replaces: 'aaaaaa' };

  it('draws the newest where it stands, with a switcher back to the earlier one', () => {
    const { el, detect } = render(v2, [v1, v2]);
    expect(el.querySelector('.versions .count')!.textContent!.trim()).toBe('v2 of 2');
    expect(el.querySelector('.head .title')!.textContent!.trim()).toBe('Rain, as a page');
    expect(el.querySelector('n-sandbox-frame')).not.toBeNull();
    const [back, forward] = [...el.querySelectorAll<HTMLButtonElement>('.versions .step')];
    expect(forward.disabled).toBe(true);
    back.click();
    detect();
    expect(el.querySelector('.versions .count')!.textContent!.trim()).toBe('v1 of 2');
    expect(el.querySelector('.head .kind')!.textContent!.trim()).toBe('Table');
    expect(el.querySelector('app-table-view')).not.toBeNull();
  });

  it('draws an earlier version, where the transcript has it, as one line to the newest', () => {
    const { el } = render(v1, [v1, v2]);
    expect(el.querySelector('.replaced-line .go')!.textContent!.trim()).toBe('Replaced by v2 below');
    expect(el.querySelector('.head')).toBeNull();
    expect(el.querySelector('table')).toBeNull();
  });

  it('shows no switcher on a block of its own', () => {
    expect(render(TABLE).el.querySelector('.versions')).toBeNull();
  });
});
