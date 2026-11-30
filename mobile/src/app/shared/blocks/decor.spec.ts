import { TestBed } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Block, StatModel } from '../../core/protocol/nocturn-protocol';
import { AMBIENCES, PLAY_MS, periodsOf } from './ambiences';
import { AmbientView } from './ambient';
import { BlockComponent } from './block';
import { glyphIcon, glyphLabel } from './glyphs';

/** An IntersectionObserver the spec moves on and off the screen. */
class FakeObserver {
  static all: FakeObserver[] = [];
  constructor(private readonly cb: (e: { isIntersecting: boolean }[]) => void) {
    FakeObserver.all.push(this);
  }
  observe(): void {}
  disconnect(): void {}
  show(on: boolean): void {
    this.cb([{ isIntersecting: on }]);
  }
}

function stat(model: StatModel): Block {
  return { kind: 'stat', title: 'Weather', body: JSON.stringify(model) };
}

const RAIN: StatModel = { value: 7, unit: '°C', caption: 'Light rain', glyph: 'cloud-rain', ambient: 'rain' };

function cell(block: Block, chrome: 'compact' | 'full' = 'compact') {
  const f = TestBed.createComponent(BlockComponent);
  f.componentRef.setInput('block', block);
  f.componentRef.setInput('chrome', chrome);
  f.detectChanges();
  const el = f.nativeElement as HTMLElement;
  const ambient = (): HTMLElement | null => el.querySelector('app-ambient');
  const tick = (ms = 0): void => {
    vi.advanceTimersByTime(ms);
    f.detectChanges();
  };
  return { f, el, ambient, tick };
}

describe('glyphs and ambiences', () => {
  let reduced = false;
  /** The icons Lucide has, as the app fetches them: the shapes of one by its name. */
  const fetched: string[] = [];
  beforeEach(async () => {
    vi.useFakeTimers();
    fetched.length = 0;
    vi.stubGlobal('fetch', async (url: URL) => {
      const name = /glyphs\/(.+)\.json$/.exec(url.pathname)![1];
      fetched.push(name);
      return name === 'sunny'
        ? new Response('missing', { status: 404 })
        : new Response(JSON.stringify([['path', { d: 'M0 0h24' }]]));
    });
    FakeObserver.all = [];
    reduced = false;
    vi.stubGlobal('IntersectionObserver', FakeObserver);
    vi.stubGlobal('matchMedia', (q: string) => ({ matches: q.includes('reduce') && reduced }));
    // The icons the cells below draw have arrived, as they have by the second glance of a session.
    for (const name of ['cloud-rain', 'fuel']) glyphIcon(name);
    await vi.advanceTimersByTimeAsync(0);
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it('draws any Lucide icon by its name, fetched once, and nothing for a name that is none', async () => {
    fetched.length = 0;
    const train = glyphIcon('train-front');
    expect(train()).toBeNull();
    await vi.advanceTimersByTimeAsync(0);
    expect(train()?.node).toEqual([['path', { d: 'M0 0h24' }]]);
    expect(glyphIcon('train-front')).toBe(train);
    expect(fetched).toEqual(['train-front']);

    // What is not a name is never asked for; a name the files lack draws nothing and is asked again.
    for (const bad of [undefined, 42, '', 'Sun', '../sun', 'a b', '-sun']) expect(glyphIcon(bad)()).toBeNull();
    expect(fetched).toEqual(['train-front']);
    const { el, f } = cell(stat({ value: 1, glyph: 'sunny' }));
    await vi.advanceTimersByTimeAsync(0);
    f.detectChanges();
    expect(fetched).toEqual(['train-front', 'sunny']);
    expect(el.querySelector('app-glyph svg')).toBeNull();
    expect(glyphLabel('cloud-rain')).toBe('cloud rain');
  });

  it('holds its box while the icon is on its way, so the figure never moves', async () => {
    const box = (el: HTMLElement) => {
      const g = el.querySelector<HTMLElement>('app-glyph')!;
      return [g.style.width, g.style.height, g.querySelector('svg') !== null];
    };
    const { el, f } = cell(stat({ value: 1, glyph: 'umbrella' }));
    expect(box(el)).toEqual(['28px', '28px', false]);
    await vi.advanceTimersByTimeAsync(0);
    f.detectChanges();
    expect(box(el)).toEqual(['28px', '28px', true]);
    const big = cell(stat({ value: 1, glyph: 'bell' }), 'full');
    expect(box(big.el)).toEqual(['40px', '40px', false]);
  });

  it('ends each layer of a cycle where it began, so the loop has no seam', () => {
    for (const a of Object.values(AMBIENCES)) {
      for (const l of a.layers) {
        expect(l.period * periodsOf(l)).toBeLessThanOrEqual(PLAY_MS);
        expect(Math.abs(l.move[0] % l.tile[0])).toBe(0);
        expect(Math.abs(l.move[1] % l.tile[1])).toBe(0);
      }
    }
    expect(PLAY_MS).toBeLessThanOrEqual(5000);
  });

  it('draws the glyph beside the figure and the ambience behind the cell', () => {
    const { el, ambient } = cell(stat(RAIN));
    expect(el.querySelector('app-stat-view app-glyph svg')).not.toBeNull();
    expect(ambient()?.dataset['ambient']).toBe('rain');
    // Behind: the first thing in the cell, everything after it placed over it.
    expect(el.firstElementChild?.tagName.toLowerCase()).toBe('app-ambient');
  });

  it('moves while it is on screen, for as long as it is, and never off screen', () => {
    const { ambient, tick } = cell(stat(RAIN));
    expect(ambient()!.classList.contains('play')).toBe(false);
    FakeObserver.all[0].show(true);
    tick();
    expect(ambient()!.classList.contains('play')).toBe(true);
    tick(60_000);
    expect(ambient()!.classList.contains('play')).toBe(true);

    FakeObserver.all[0].show(false);
    tick();
    expect(ambient()!.classList.contains('play')).toBe(false);
    FakeObserver.all[0].show(true);
    tick();
    expect(ambient()!.classList.contains('play')).toBe(true);
  });

  it('plays again when its value changes, once it is seen', () => {
    const { f, ambient, tick } = cell(stat(RAIN));
    FakeObserver.all[0].show(true);
    tick(6000);
    FakeObserver.all[0].show(false);
    f.componentRef.setInput('block', stat({ ...RAIN, value: 8 }));
    tick();
    expect(ambient()!.classList.contains('play')).toBe(false);
    FakeObserver.all[0].show(true);
    tick();
    expect(ambient()!.classList.contains('play')).toBe(true);
    // Off screen mid-play: it stops.
    FakeObserver.all[0].show(false);
    tick();
    expect(ambient()!.classList.contains('play')).toBe(false);
  });

  it('plays again when its glyph is tapped, and the tap is not the cell’s', () => {
    const { el, ambient, tick } = cell(stat(RAIN));
    FakeObserver.all[0].show(true);
    tick(6000);
    const key = el.querySelector<HTMLButtonElement>('app-glyph button')!;
    expect(key.getAttribute('aria-label')).toBe('cloud rain: show the rain again');
    const outer = vi.fn();
    el.addEventListener('click', outer);
    key.click();
    tick();
    expect(outer).not.toHaveBeenCalled();
    expect(ambient()!.classList.contains('play')).toBe(true);
  });

  it('under reduced motion is only the still frame', () => {
    reduced = true;
    const { el, ambient, tick } = cell(stat(RAIN));
    FakeObserver.all[0].show(true);
    tick();
    el.querySelector<HTMLButtonElement>('app-glyph button')!.click();
    tick();
    expect(ambient()).not.toBeNull();
    expect(ambient()!.classList.contains('play')).toBe(false);
  });

  it('draws a glyph without an ambience as a picture, not a key', () => {
    const { el, ambient } = cell(stat({ value: 1.699, unit: '€', glyph: 'fuel' }));
    expect(ambient()).toBeNull();
    expect(el.querySelector('app-glyph button')).toBeNull();
    expect(el.querySelector('app-glyph [role=img]')?.getAttribute('aria-label')).toBe('fuel');
  });

  it('draws the ambience behind a block in a chat’s box too', () => {
    const { el } = cell(stat(RAIN), 'full');
    expect(el.querySelector('.body > app-ambient')).not.toBeNull();
  });
});
