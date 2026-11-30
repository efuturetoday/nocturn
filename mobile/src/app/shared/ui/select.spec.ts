import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { NSelect } from './select';
import type { Choice } from './types';

@Component({ imports: [NSelect], template: `<n-select [options]="options" [(value)]="value" />` })
class Host {
  options: Choice[] = [
    { value: 'once', label: 'Once' },
    { value: 'chat', label: '2 h · this chat' },
    {
      value: 'always',
      label: 'Always',
      locked: true,
      reason: 'Always, in every chat is locked: this tool always asks.',
    },
  ];
  value = signal<string | null>('once');
}

@Component({
  imports: [NSelect],
  template: `<n-select [options]="options" [(value)]="value" (picked)="picks.push($event)" />`,
})
class ActionHost {
  options: Choice[] = [
    { value: 'a.cc', label: 'a.cc' },
    { value: '+add', label: '+ Add', action: true },
  ];
  value = signal<string | null>('a.cc');
  picks: string[] = [];
}

describe('n-select', () => {
  it('an action option emits picked, keeps the value and can be tapped again', () => {
    const f = TestBed.createComponent(ActionHost);
    f.detectChanges();
    const cells = [...f.nativeElement.querySelectorAll('button')] as HTMLButtonElement[];
    cells[1].click();
    cells[1].click();
    f.detectChanges();
    expect(f.componentInstance.picks).toEqual(['+add', '+add']);
    expect(f.componentInstance.value()).toBe('a.cc');
    expect(cells[0].classList).toContain('on');
  });

  it('lights the chosen cell and moves on a tap', () => {
    const f = TestBed.createComponent(Host);
    f.detectChanges();
    const cells = [...f.nativeElement.querySelectorAll('button')] as HTMLButtonElement[];
    expect(cells[0].classList).toContain('on');
    cells[1].click();
    f.detectChanges();
    expect(f.componentInstance.value()).toBe('chat');
    expect(cells[1].getAttribute('aria-checked')).toBe('true');
  });

  it('a locked option is disabled, shows a lock and says why', () => {
    const f = TestBed.createComponent(Host);
    f.detectChanges();
    const locked: HTMLButtonElement = f.nativeElement.querySelector('button.locked');
    expect(locked.disabled).toBe(true);
    expect(locked.querySelector('svg')).not.toBeNull();
    expect(f.nativeElement.querySelector('.reason').textContent).toContain('this tool always asks');
  });
});
