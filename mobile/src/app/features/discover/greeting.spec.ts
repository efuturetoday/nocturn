import { TestBed } from '@angular/core/testing';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { Greeting, GreetingMemory, LEAD, NAME } from './greeting';

function reduceMotion(reduce: boolean): void {
  vi.stubGlobal('matchMedia', (query: string) => ({
    matches: reduce && query.includes('prefers-reduced-motion: reduce'),
    media: query,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
  }));
}

function render() {
  const f = TestBed.createComponent(Greeting);
  f.detectChanges();
  const el: HTMLElement = f.nativeElement;
  const tapCaret = () => {
    el.querySelector<HTMLElement>('.caret')!.click();
    f.detectChanges();
  };
  return { el, tapCaret };
}

describe('greeting', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('gives a screen reader the name and the words at once, the animated letters hidden', () => {
    reduceMotion(false);
    const { el } = render();
    const h1 = el.querySelector('h1')!;
    expect(h1.querySelector('.vh')!.textContent).toBe(NAME);
    expect(h1.querySelector('.mark')!.getAttribute('aria-hidden')).toBe('true');
    expect(el.querySelector('.lead')!.textContent).toBe(LEAD);
  });

  it('lays out every letter from the start, so the mark never changes its width while typing', () => {
    reduceMotion(false);
    const { el } = render();
    expect(el.classList).toContain('typing');
    const letters = [...el.querySelectorAll('.name .letter')].map((l) => l.textContent);
    expect(letters.join('')).toBe(NAME);
    // greeting.scss counts the letters (its typing steps and the caret's walk back): seven.
    expect(NAME.length).toBe(7);
  });

  it('types itself in once an app start, not on every return to the page', () => {
    reduceMotion(false);
    expect(render().el.classList).toContain('typing');
    expect(TestBed.inject(GreetingMemory).typed).toBe(true);
    const again = render().el;
    expect(again.classList).not.toContain('typing');
    expect(again.querySelector('.name')!.textContent).toBe(NAME);
  });

  it('wakes on a tap: the name stands typed and a new caret blinks', () => {
    reduceMotion(false);
    const { el, tapCaret } = render();
    const first = el.querySelector('.caret');
    tapCaret();
    expect(el.classList).not.toContain('typing');
    const woken = el.querySelector('.caret')!;
    expect(woken).not.toBe(first);
    expect(woken.classList).toContain('wake');
    expect(el.querySelectorAll('.caret').length).toBe(1);
  });

  it('stands still and fully typed under reduced motion, and a tap does nothing', () => {
    reduceMotion(true);
    const { el, tapCaret } = render();
    expect(el.classList).toContain('still');
    expect(el.classList).not.toContain('typing');
    expect(el.querySelector('.name')!.textContent).toBe(NAME);
    tapCaret();
    expect(el.querySelector('.caret')!.classList).not.toContain('wake');
  });
});
