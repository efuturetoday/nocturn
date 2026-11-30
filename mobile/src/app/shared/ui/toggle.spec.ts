import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { NToggle } from './toggle';

@Component({ imports: [NToggle], template: `<n-toggle [(checked)]="on" label="Use for new chats too" />` })
class Host {
  on = signal(false);
}

describe('n-toggle', () => {
  it('is a switch that says on or off beside itself', () => {
    const f = TestBed.createComponent(Host);
    f.detectChanges();
    const el: HTMLElement = f.nativeElement.querySelector('n-toggle');
    const sw = el.querySelector('button')!;
    expect(sw.getAttribute('role')).toBe('switch');
    expect(el.querySelector('.word')!.textContent).toBe('off');

    sw.click();
    f.detectChanges();
    expect(f.componentInstance.on()).toBe(true);
    expect(sw.getAttribute('aria-checked')).toBe('true');
    expect(el.querySelector('.word')!.textContent).toBe('on');
    expect(el.classList).toContain('on');
  });
});
