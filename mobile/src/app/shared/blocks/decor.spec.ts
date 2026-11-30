import { TestBed } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Block, StatModel } from '../../core/protocol/nocturn-protocol';
import { AMBIENCES, PLAY_MS, periodsOf } from './ambiences';
import { AmbientView } from './ambient';
import { BlockComponent } from './block';
import { GLYPHS, glyphOf } from './glyphs';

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

const RAIN: StatModel = { value: 7, unit: '°C', caption: 'Light rain', glyph: 'rain', ambient: 'rain' };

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
  beforeEach(() => {
    vi.useFakeTimers();
    FakeObserver.all = [];
    reduced = false;
    vi.stubGlobal('IntersectionObserver', FakeObserver);
    vi.stubGlobal('matchMedia', (q: string) => ({ matches: q.includes('reduce') && reduced }));
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it('draws every glyph of the set, and nothing for a name it does not know', () => {
    for (const name of Object.keys(GLYPHS)) expect(glyphOf(name)).not.toBeNull();
    expect(glyphOf('sunny')).toBeNull();
    expect(glyphOf(undefined)).toBeNull();
    const { el } = cell(stat({ value: 1, glyph: 'sunny' as never }));
    expect(el.querySelector('app-glyph svg')).toBeNull();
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
    expect(key.getAttribute('aria-label')).toBe('Rain: show the rain again');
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
    expect(el.querySelector('app-glyph [role=img]')?.getAttribute('aria-label')).toBe('Fuel');
  });

  it('draws the ambience behind a block in a chat’s box too', () => {
    const { el } = cell(stat(RAIN), 'full');
    expect(el.querySelector('.body > app-ambient')).not.toBeNull();
  });
});
