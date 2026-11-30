import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { NTabs, indicatorAt, keepInView, stepTab } from './tabs';
import type { Choice } from './types';

@Component({ imports: [NTabs], template: `<n-tabs [items]="items" [(value)]="value" label="Inbox" />` })
class Host {
  items: Choice[] = [
    { value: 'waiting', label: 'Waiting', count: 2, countAsk: true },
    { value: 'recent', label: 'Recent' },
    { value: 'backup', label: 'backup', sub: 'agent' },
  ];
  value = signal<string | null>('waiting');
}

describe('n-tabs', () => {
  it('underlines the active tab, carries counts and sub-lines, and switches on a tap', () => {
    const f = TestBed.createComponent(Host);
    f.detectChanges();
    const el: HTMLElement = f.nativeElement.querySelector('n-tabs');
    expect(el.getAttribute('role')).toBe('tablist');
    const tabs = [...el.querySelectorAll('button')] as HTMLButtonElement[];
    expect(tabs[0].classList).toContain('on');
    expect(tabs[0].querySelector('.count.ask')!.textContent).toBe('2');
    expect(tabs[2].querySelector('.sub')!.textContent).toBe('agent');

    tabs[1].click();
    f.detectChanges();
    expect(f.componentInstance.value()).toBe('recent');
    expect(tabs[1].getAttribute('aria-selected')).toBe('true');
    expect(tabs[0].classList).not.toContain('on');
  });

  it('keeps one tab in the tab order and moves with the arrow keys', () => {
    const f = TestBed.createComponent(Host);
    f.detectChanges();
    const el: HTMLElement = f.nativeElement.querySelector('n-tabs');
    const tabs = [...el.querySelectorAll('button')] as HTMLButtonElement[];
    expect(tabs.map((t) => t.tabIndex)).toEqual([0, -1, -1]);

    tabs[0].dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowRight', bubbles: true }));
    f.detectChanges();
    expect(f.componentInstance.value()).toBe('recent');
    expect(document.activeElement).toBe(tabs[1]);
    expect(tabs.map((t) => t.tabIndex)).toEqual([-1, 0, -1]);

    tabs[1].dispatchEvent(new KeyboardEvent('keydown', { key: 'End', bubbles: true }));
    f.detectChanges();
    expect(f.componentInstance.value()).toBe('backup');
  });

  it('marks a menu tab and says when the chosen tab is pressed again', () => {
    const f = TestBed.createComponent(MenuHost);
    f.detectChanges();
    const tabs = [...f.nativeElement.querySelectorAll('n-tabs button')] as HTMLButtonElement[];
    expect(tabs[1].getAttribute('aria-haspopup')).toBe('dialog');
    expect(tabs[1].querySelector('svg.menu')).not.toBeNull();
    expect(tabs[0].getAttribute('aria-haspopup')).toBeNull();

    tabs[1].click();
    f.detectChanges();
    expect(f.componentInstance.value()).toBe('agent:backup');
    expect(f.componentInstance.again).toEqual([]);
    tabs[1].click();
    expect(f.componentInstance.again).toEqual(['agent:backup']);
  });
});

@Component({
  imports: [NTabs],
  template: `<n-tabs [items]="items" [(value)]="value" (reselect)="again.push($event)" label="Holder" />`,
})
class MenuHost {
  items: Choice[] = [
    { value: 'chat', label: 'Chat' },
    { value: 'agent:backup', label: 'backup', sub: 'agent', menu: true },
  ];
  value = signal<string | null>('chat');
  again: string[] = [];
}

describe('stepTab', () => {
  const items = [
    { value: 'a', label: 'A' },
    { value: 'b', label: 'B', locked: true },
    { value: 'c', label: 'C' },
  ];
  it('steps over locked tabs and stops at the ends', () => {
    expect(stepTab(items, 'a', 'ArrowRight')).toBe('c');
    expect(stepTab(items, 'c', 'ArrowLeft')).toBe('a');
    expect(stepTab(items, 'a', 'ArrowLeft')).toBeNull();
    expect(stepTab(items, 'c', 'ArrowRight')).toBeNull();
  });
  it('goes to the first and last open tab', () => {
    expect(stepTab(items, 'c', 'Home')).toBe('a');
    expect(stepTab([...items, { value: 'd', label: 'D', locked: true }], 'a', 'End')).toBe('c');
  });
});

describe('indicatorAt', () => {
  const boxes = [
    { left: 16, width: 60 },
    { left: 98, width: 100 },
  ];
  it('sits under a tab, and between two runs its edge and width between theirs', () => {
    expect(indicatorAt(0, boxes)).toEqual({ left: 16, width: 60 });
    expect(indicatorAt(0.5, boxes)).toEqual({ left: 57, width: 80 });
    expect(indicatorAt(1, boxes)).toEqual({ left: 98, width: 100 });
  });
  it('is nowhere without tabs or a chosen one, and holds at the last', () => {
    expect(indicatorAt(0, [])).toBeNull();
    expect(indicatorAt(-1, boxes)).toBeNull();
    expect(indicatorAt(1.4, boxes)).toEqual({ left: 98, width: 100 });
  });
});

describe('keepInView', () => {
  it('scrolls the row only when the underline leaves it', () => {
    expect(keepInView({ left: 40, width: 60 }, 0, 300, 16)).toBeNull();
    expect(keepInView({ left: 320, width: 60 }, 0, 300, 16)).toBe(96);
    expect(keepInView({ left: 40, width: 60 }, 100, 300, 16)).toBe(24);
  });
});
