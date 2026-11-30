import { Component, signal } from '@angular/core';
import { TestBed, type ComponentFixture } from '@angular/core/testing';
import { describe, expect, it, vi } from 'vitest';
import { NPager, NPane, nearPanes, pagePosition, settledIndex, tabSpot } from './pager';
import { NTabs } from './tabs';
import type { Choice } from './types';

describe('pagePosition', () => {
  it('counts the scroll in panes and has none without a width', () => {
    expect(pagePosition(0, 390)).toBe(0);
    expect(pagePosition(585, 390)).toBe(1.5);
    expect(pagePosition(120, 0)).toBeNull();
  });
});

describe('settledIndex', () => {
  it('names the pane the scroll rests on, and none between two', () => {
    expect(settledIndex(1, 3)).toBe(1);
    expect(settledIndex(1.004, 3)).toBe(1);
    expect(settledIndex(1.5, 3)).toBeNull();
    expect(settledIndex(0.9, 3)).toBeNull();
  });
  it('stays within the panes there are', () => {
    expect(settledIndex(3, 3)).toBe(2);
    expect(settledIndex(0, 0)).toBeNull();
  });
});

describe('nearPanes', () => {
  it('renders what the scroll shows and the neighbours of the resting pane', () => {
    expect(nearPanes(0, 0, 4)).toEqual([0, 1]);
    expect(nearPanes(2, 2, 4)).toEqual([1, 2, 3]);
    expect(nearPanes(2.4, 1, 5)).toEqual([0, 1, 2, 3]);
  });
});

describe('tabSpot', () => {
  it('is the pane index when every tab has a pane', () => {
    expect(tabSpot(0.25, [0, 1, 2])).toBe(0.25);
  });
  it('runs across a locked tab, which has no pane', () => {
    // Tabs a, b (locked), c: panes a and c.
    expect(tabSpot(0, [0, 2])).toBe(0);
    expect(tabSpot(0.5, [0, 2])).toBe(1);
    expect(tabSpot(1, [0, 2])).toBe(2);
  });
  it('holds at the ends while the scroll overshoots', () => {
    expect(tabSpot(-0.2, [0, 1])).toBe(0);
    expect(tabSpot(1.3, [0, 1])).toBe(1);
  });
});

@Component({
  imports: [NTabs, NPager, NPane],
  template: `
    <n-tabs [items]="items" [(value)]="value" [pager]="pager" label="Test" />
    <n-pager #pager [items]="items" [(value)]="value">
      <ng-template nPane let-v>
        <p class="body">pane {{ v }}</p>
      </ng-template>
      <ng-template nPane="d">
        <p class="body">the last one</p>
      </ng-template>
    </n-pager>
  `,
})
class Host {
  items: Choice[] = [
    { value: 'a', label: 'A' },
    { value: 'b', label: 'B' },
    { value: 'c', label: 'C' },
    { value: 'd', label: 'D' },
  ];
  value = signal<string | null>('a');
}

const WIDTH = 300;

/** The pager laid out WIDTH wide, as jsdom lays out nothing; scrollTo moves it at once. */
function mount(): { f: ComponentFixture<Host>; pager: HTMLElement; scrollTo: ReturnType<typeof vi.fn> } {
  const f = TestBed.createComponent(Host);
  const pager: HTMLElement = f.nativeElement.querySelector('n-pager');
  Object.defineProperty(pager, 'clientWidth', { configurable: true, get: () => WIDTH });
  const scrollTo = vi.fn((o: ScrollToOptions) => {
    pager.scrollLeft = o.left ?? 0;
  });
  pager.scrollTo = scrollTo as unknown as typeof pager.scrollTo;
  f.detectChanges();
  return { f, pager, scrollTo };
}

function scrollTo(f: ComponentFixture<Host>, pager: HTMLElement, left: number, end = false): void {
  pager.scrollLeft = left;
  pager.dispatchEvent(new Event('scroll'));
  if (end) pager.dispatchEvent(new Event('scrollend'));
  f.detectChanges();
}

describe('n-pager with n-tabs', () => {
  it('gives every tab a tabpanel, named both ways', () => {
    const { f } = mount();
    const el: HTMLElement = f.nativeElement;
    const tabs = [...el.querySelectorAll('n-tabs button')];
    const panes = [...el.querySelectorAll('ion-content[role="tabpanel"]')];
    expect(panes.length).toBe(4);
    tabs.forEach((t, i) => {
      expect(t.getAttribute('aria-controls')).toBe(panes[i].id);
      expect(panes[i].getAttribute('aria-labelledby')).toBe(t.id);
    });
  });

  it('renders the shown pane and its neighbour only, and keeps the rest out of reach', () => {
    const { f } = mount();
    const panes = [...(f.nativeElement as HTMLElement).querySelectorAll('ion-content.pane')];
    expect(panes.map((p) => p.querySelector('.body')?.textContent ?? null)).toEqual(['pane a', 'pane b', null, null]);
    expect(panes.map((p) => p.hasAttribute('inert'))).toEqual([false, true, true, true]);
  });

  it('a drag moves the underline with it, and where it comes to rest becomes the value', () => {
    const { f, pager } = mount();
    const el: HTMLElement = f.nativeElement;
    const tabs = [...el.querySelectorAll('n-tabs button')];

    scrollTo(f, pager, WIDTH * 0.4);
    expect(f.componentInstance.value()).toBe('a');
    expect(tabs[0].classList).toContain('on');

    scrollTo(f, pager, WIDTH * 0.6);
    expect(tabs[1].classList).toContain('on');
    expect(f.componentInstance.value()).toBe('a');
    // Both panes are there while it is between them; the one beyond is now rendered too.
    expect(el.querySelectorAll('.body').length).toBe(2);

    scrollTo(f, pager, WIDTH, true);
    expect(f.componentInstance.value()).toBe('b');
    expect(tabs[1].getAttribute('aria-selected')).toBe('true');
    const panes = [...el.querySelectorAll('ion-content.pane')];
    expect(panes.map((p) => p.hasAttribute('inert'))).toEqual([true, false, true, true]);
    expect(panes[2].querySelector('.body')?.textContent).toBe('pane c');
  });

  it('a scroll that ends between two panes changes nothing; one held by a finger waits for it', () => {
    const { f, pager } = mount();
    scrollTo(f, pager, WIDTH * 0.5, true);
    expect(f.componentInstance.value()).toBe('a');

    pager.dispatchEvent(new Event('touchstart'));
    scrollTo(f, pager, WIDTH, true);
    expect(f.componentInstance.value()).toBe('a');
  });

  it('a tapped tab scrolls the pager to its pane, smoothly', () => {
    const { f, pager, scrollTo: to } = mount();
    const tabs = [...(f.nativeElement as HTMLElement).querySelectorAll<HTMLButtonElement>('n-tabs button')];
    tabs[3].click();
    f.detectChanges();
    expect(to).toHaveBeenLastCalledWith({ left: WIDTH * 3, behavior: 'smooth' });
    // A pane template of its own for `d`, rendered before the scroll arrives.
    const last = [...(f.nativeElement as HTMLElement).querySelectorAll('ion-content.pane')][3];
    expect(last.querySelector('.body')?.textContent).toBe('the last one');
    pager.dispatchEvent(new Event('scrollend'));
    f.detectChanges();
    expect(f.componentInstance.value()).toBe('d');
  });

  it('under reduced motion a tapped tab switches at once', () => {
    vi.stubGlobal('matchMedia', () => ({ matches: true }) as MediaQueryList);
    const { f, scrollTo: to } = mount();
    [...(f.nativeElement as HTMLElement).querySelectorAll<HTMLButtonElement>('n-tabs button')][2].click();
    f.detectChanges();
    expect(to).toHaveBeenLastCalledWith({ left: WIDTH * 2, behavior: 'instant' });
    vi.unstubAllGlobals();
  });

  it('shows the first pane while the value names none', () => {
    const f = TestBed.createComponent(Host);
    f.componentInstance.value.set(null);
    f.detectChanges();
    const panes = [...(f.nativeElement as HTMLElement).querySelectorAll('ion-content.pane')];
    expect(panes[0].querySelector('.body')?.textContent).toBe('pane a');
    expect(panes[0].hasAttribute('inert')).toBe(false);
  });

  it('a tap on the edge strip reaches what lies under it', () => {
    const { f } = mount();
    const el: HTMLElement = f.nativeElement;
    const strip = el.querySelector<HTMLElement>('ion-content.pane .edge')!;
    const under = el.querySelector<HTMLElement>('ion-content.pane .body')!;
    const clicked = vi.fn();
    under.addEventListener('click', clicked);
    const before = document.elementFromPoint;
    document.elementFromPoint = () => under;
    strip.dispatchEvent(new MouseEvent('click', { bubbles: true, clientX: 8, clientY: 40 }));
    document.elementFromPoint = before;
    expect(clicked).toHaveBeenCalledTimes(1);
  });
});
