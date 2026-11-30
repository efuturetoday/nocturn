import type { Animation } from '@ionic/angular/standalone';
import { describe, expect, it } from 'vitest';
import { pageTransition } from './page-transition';

/** A routed page as the outlet holds it: our header (its host display: contents) and content. */
function page(): HTMLElement {
  const el = document.createElement('div');
  el.className = 'ion-page';
  const host = document.createElement('n-page-header');
  host.appendChild(document.createElement('ion-header'));
  el.append(host, document.createElement('ion-content'));
  return el;
}

/** Every element any animation in the tree moves. */
function moved(a: Animation): Element[] {
  return [...a.elements, ...a.childAnimations.flatMap(moved)];
}

function run(direction: 'forward' | 'back', leaving: HTMLElement | null = page()) {
  const nav = document.createElement('ion-router-outlet');
  const entering = page();
  if (leaving) nav.append(leaving);
  nav.append(entering);
  const root = pageTransition(nav, {
    enteringEl: entering,
    leavingEl: leaving ?? undefined,
    direction,
    baseEl: nav,
    progressAnimation: false,
    showGoBack: true,
  } as never);
  return { root, entering, leaving };
}

describe('pageTransition', () => {
  for (const direction of ['forward', 'back'] as const) {
    it(`moves both pages whole, header, strip and content as one box, ${direction}`, () => {
      const { root, entering, leaving } = run(direction);
      const all = moved(root);
      expect(all).toContain(entering);
      expect(all).toContain(leaving);
      // Nothing inside a page moves on its own: a header that stood still while its content slid
      // (or the other way round) is what this transition exists to prevent.
      expect(all.every((el) => el.classList.contains('ion-page'))).toBe(true);
    });
  }

  it('runs without a page to leave (a cold start onto a route)', () => {
    const { root, entering } = run('forward', null);
    expect(moved(root)).toEqual([entering]);
  });
});
