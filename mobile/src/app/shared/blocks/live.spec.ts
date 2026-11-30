import { TestBed } from '@angular/core/testing';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import type { Block, WidgetSize } from '../../core/protocol/nocturn-protocol';
import { ToastService } from '../../core/services/toast.service';
import type { ControlAnswer } from '../../core/services/widget.service';
import { BlockComponent } from './block';
import { frameBlock, type LiveBlock, type UseLiveControl } from './live';
import { BLOCK_KINDS } from './registry';

function draw(
  block: Block,
  opts: { chrome?: 'full' | 'none' | 'compact'; live?: LiveBlock; use?: UseLiveControl; size?: WidgetSize } = {},
): { el: HTMLElement; cmp: BlockComponent; detect: () => void } {
  const f = TestBed.createComponent(BlockComponent);
  f.componentRef.setInput('block', block);
  f.componentRef.setInput('chrome', opts.chrome ?? 'none');
  if (opts.live) f.componentRef.setInput('live', opts.live);
  if (opts.use) f.componentRef.setInput('use', opts.use);
  if (opts.size) f.componentRef.setInput('size', opts.size);
  f.detectChanges();
  return { el: f.nativeElement as HTMLElement, cmp: f.componentInstance, detect: () => f.detectChanges() };
}

const glance = (kind: string, model: unknown): Block => frameBlock(kind, model, 'Glance');

const LIVE: LiveBlock = {
  title: 'Departures',
  state: { state: 'allow', word: '08:50', hollow: false },
  waiting: false,
  stale: false,
  controls: [],
};

const settle = (): Promise<void> => new Promise((r) => setTimeout(r, 0));

describe('the glance kinds, drawn by app-block like every kind', () => {
  beforeAll(() => vi.stubGlobal('fetch', () => Promise.reject(new Error('no files here'))));

  it('draws a stat with its unit, its trend and its caption, as text', () => {
    const { el } = draw(
      glance('stat', { value: 1.699, unit: '€', caption: '<b>Jet</b>', trend: { direction: 'down', delta: -0.02 } }),
    );

    expect(el.querySelector('app-stat-view .figure')!.textContent).toBe('1.699');
    expect(el.querySelector('.trend')!.textContent).toBe('▼ 0.02');
    expect(el.querySelector('.caption')!.textContent).toBe('<b>Jet</b>');
    expect(el.querySelector('b')).toBeNull();
  });

  it('draws a list’s rows and says how many more there are', () => {
    const { el } = draw(
      glance('list', { items: [{ title: 'S5', subtitle: 'Potsdam', trailing: '14:05', badge: '+3' }], more: 4 }),
    );

    expect(el.querySelector('app-list-view .title')!.textContent).toBe('S5');
    expect(el.querySelector('.more')!.textContent).toContain('4 more');
  });

  it('lights a status level’s LED and keeps its words in ink', () => {
    const { el } = draw(glance('status', { level: 'error', state: 'Delayed', detail: 'Out for delivery tomorrow' }));

    expect(el.querySelector('app-status-view .state')!.textContent).toBe('Delayed');
    expect(el.querySelector('app-status-view n-led')).toBeTruthy();
  });

  it('counts down to a moment', () => {
    const at = new Date(Date.now() + 12 * 60_000 + 5_000).toISOString();
    const { el } = draw(glance('countdown', { at, seconds: 0, label: 'Next train' }));

    expect(el.querySelector('app-countdown-view .figure')!.textContent).toBe('12 min');
  });

  it('says why a body that is not a model cannot be drawn', () => {
    const { el } = draw({ kind: 'stat', body: '[1, 2]' });

    expect(el.querySelector('app-block-problem')!.textContent).toContain('Could not draw this stat');
  });

  it('opens no full screen on a held finger: a glance is not worth it, a chart is', () => {
    expect(BLOCK_KINDS['stat'].full).toBe(false);
    expect(BLOCK_KINDS['chart'].full).toBe(true);
    const { el, cmp } = draw(glance('stat', { value: 1 }));
    el.querySelector('.bare')!.dispatchEvent(new Event('contextmenu', { bubbles: true, cancelable: true }));
    expect((cmp as unknown as { fullOpen(): boolean }).fullOpen()).toBe(false);
  });

  it('offers no Full key in a box for a glance', () => {
    const { el } = draw(glance('stat', { value: 1 }), { chrome: 'full' });

    expect([...el.querySelectorAll('.head .key')].map((k) => k.textContent!.trim())).toEqual(['Source', 'More']);
  });
});

describe('a live frame as a block', () => {
  it('is the block a view hands, or the model as JSON under the view’s kind', () => {
    const chart: Block = { kind: 'chart', title: 'Next 24 hours', body: '{}' };

    expect(frameBlock('chart', { block: chart }, 'Temperature')).toEqual(chart);
    expect(frameBlock('stat', { value: 3 }, 'Fuel')).toEqual({ kind: 'stat', title: 'Fuel', body: '{"value":3}' });
    expect(frameBlock('stat', undefined, 'Fuel').body).toBe('');
  });
});

describe('app-block, compact: a cell of a panel', () => {
  beforeAll(() => vi.stubGlobal('fetch', () => Promise.reject(new Error('no files here'))));

  const LIST = glance('list', { items: [1, 2, 3, 4].map((n) => ({ title: `S${n}` })) });

  it('has a cap line with its LED, title and `…`, the drawing compact, and no box keys', () => {
    const { el } = draw(LIST, { chrome: 'compact', live: LIVE });

    expect(el.classList).toContain('compact');
    expect(el.dataset['size']).toBe('wide');
    expect(el.querySelector('.cell-head n-led')).toBeTruthy();
    expect(el.querySelector('.cell-title')!.textContent!.trim()).toBe('Departures');
    expect(el.querySelector('.cell-word')!.textContent!.trim()).toBe('08:50');
    expect(el.querySelector('.head')).toBeNull();
    expect(el.querySelectorAll('app-list-view .item')).toHaveLength(3);
  });

  it('shows more rows in a tall cell, and a size its kind refuses at the kind’s default', () => {
    const items = [1, 2, 3, 4, 5, 6, 7, 8, 9, 10].map((n) => ({ title: `S${n}` }));
    const tall = draw(glance('list', { items }), { chrome: 'compact', live: LIVE, size: 'tall' }).el;
    expect(tall.dataset['size']).toBe('tall');
    expect(tall.querySelectorAll('app-list-view .item')).toHaveLength(8);
    const refused = draw(glance('list', { items }), { chrome: 'compact', live: LIVE, size: 'small' }).el;
    expect(refused.dataset['size']).toBe('wide');
    expect(refused.querySelectorAll('app-list-view .item')).toHaveLength(3);
  });

  it('keeps the word off a narrow cell that is fine, and says a failure in a line, the frame quieter', () => {
    const stat = glance('stat', { value: 1 });
    expect(draw(stat, { chrome: 'compact', live: LIVE }).el.querySelector('.cell-word')).toBeNull();
    const failed = draw(stat, {
      chrome: 'compact',
      live: { ...LIVE, stale: true, state: { state: 'danger', word: 'failed', hollow: false, line: 'timeout' } },
    }).el;
    expect(failed.classList).toContain('stale');
    expect(failed.querySelector('.cell-word')!.textContent!.trim()).toBe('failed');
    expect(failed.querySelector('.cell-line')!.textContent).toBe('timeout');
  });

  it('offers Review while its request waits, and says when it has nothing yet', () => {
    const { el, cmp } = draw(
      { kind: 'stat', title: 'Fuel', body: '' },
      { chrome: 'compact', live: { ...LIVE, waiting: true } },
    );
    const reviewed = vi.fn();
    cmp.review.subscribe(reviewed);

    expect(el.querySelector('.quiet')!.textContent).toContain('Nothing to show yet');
    (el.querySelector('.cell-review') as HTMLButtonElement).click();
    expect(reviewed).toHaveBeenCalled();
  });

  it('asks for its menu on `…` and on a long press', () => {
    const { el, cmp } = draw(glance('stat', { value: 1 }), { chrome: 'compact', live: LIVE });
    const asked = vi.fn();
    cmp.more.subscribe(asked);

    (el.querySelector('.cell-more') as HTMLButtonElement).click();
    el.dispatchEvent(new Event('contextmenu', { bubbles: true, cancelable: true }));
    expect(asked).toHaveBeenCalledTimes(2);
  });

  it('draws its controls through the controls registry, a kind it does not know left out', () => {
    const controls = [
      { kind: 'segment', model: { param: 'fuel', options: [{ value: 'e5' }, { value: 'e10' }], selected: 'e5' } },
      { kind: 'gauge', model: {} },
      { kind: 'action', model: { label: 'Refresh' } },
    ];
    const { el } = draw(glance('stat', { value: 1 }), {
      chrome: 'compact',
      live: { ...LIVE, controls },
      use: () => Promise.resolve({ ok: true, result: null }),
    });

    expect(el.querySelector('.controls app-widget-segment')).toBeTruthy();
    expect(el.querySelector('.controls app-widget-action')!.textContent!.trim()).toBe('Refresh');
    expect(el.querySelectorAll('.controls > *')).toHaveLength(2);
  });

  it('uses its drill-in on a tap of the drawing and shows the detail as a block of its own', async () => {
    const used: number[] = [];
    const use: UseLiveControl = (i) => {
      used.push(i);
      return Promise.resolve<ControlAnswer>({
        ok: true,
        result: { kind: 'list', model: { items: [{ title: 'Jet' }] } },
      });
    };
    const { el, cmp, detect } = draw(glance('stat', { value: 1 }), {
      chrome: 'compact',
      live: { ...LIVE, controls: [{ kind: 'drill', model: { label: 'All stations' } }] },
      use,
    });

    const view = el.querySelector('.cell-view') as HTMLElement;
    expect(view.classList).toContain('tappable');
    view.click();
    await settle();
    detect();
    expect(used).toEqual([0]);
    const detail = (cmp as unknown as { detail(): { label: string; block: Block } | null }).detail();
    expect(detail).toEqual({
      label: 'All stations',
      block: { kind: 'list', title: 'All stations', body: '{"items":[{"title":"Jet"}]}' },
    });
  });

  it('leaves a tap on a chart to the chart, which reads it; its drill-in stays a key', () => {
    expect(BLOCK_KINDS['chart'].pointer).toBe(true);
    const used: number[] = [];
    const { el } = draw(
      { kind: 'chart', title: 'Temperature', body: '{"mark":"line","data":{"values":[]}}' },
      {
        chrome: 'compact',
        live: { ...LIVE, controls: [{ kind: 'drill', model: { label: 'Now' } }] },
        use: (i) => {
          used.push(i);
          return Promise.resolve({ ok: true, result: null });
        },
      },
    );
    const view = el.querySelector('.cell-view') as HTMLElement;
    expect(view.classList).not.toContain('tappable');
    expect(view.getAttribute('role')).toBeNull();
    view.click();
    expect(used).toEqual([]);
    expect(el.querySelector('.controls app-widget-drill')!.textContent!.trim()).toBe('Now');
  });

  it('says an action key’s answer in a toast', async () => {
    const said: string[] = [];
    TestBed.configureTestingModule({
      providers: [{ provide: ToastService, useValue: { show: (t: string) => said.push(t) } }],
    });
    const { el } = draw(glance('stat', { value: 1 }), {
      chrome: 'compact',
      live: { ...LIVE, controls: [{ kind: 'action', model: { label: 'Ping' } }] },
      use: () => Promise.resolve({ ok: true, result: { answer: 'Pinged.' } }),
    });

    (el.querySelector('app-widget-action button') as HTMLButtonElement).click();
    await settle();
    expect(said).toEqual(['Pinged.']);
  });
});
