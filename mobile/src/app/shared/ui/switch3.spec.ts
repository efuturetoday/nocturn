import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { NSwitch3 } from './switch3';
import type { Cell } from './types';

@Component({
  imports: [NSwitch3],
  template: `<n-switch3 [(value)]="value" [unavailable]="unavailable()" label="Chat on http_read" />`,
})
class Host {
  value = signal<Cell | null>('ask');
  unavailable = signal<Cell[]>([]);
}

describe('n-switch3', () => {
  it('lights the chosen key and changes it on a tap', () => {
    const f = TestBed.createComponent(Host);
    f.detectChanges();
    const keys = [...f.nativeElement.querySelectorAll('button')] as HTMLButtonElement[];
    expect(keys.map((k) => k.textContent!.trim())).toEqual(['Allow', 'Ask', 'Off']);
    expect(keys[1].classList).toContain('on');
    expect(keys[1].getAttribute('aria-checked')).toBe('true');

    keys[2].click();
    f.detectChanges();
    expect(f.componentInstance.value()).toBe('off');
    expect(keys[2].classList).toContain('on');
    expect(keys[1].classList).not.toContain('on');
  });

  it('a key that cannot be chosen is disabled', () => {
    const f = TestBed.createComponent(Host);
    f.componentInstance.unavailable.set(['allow']);
    f.detectChanges();
    const allow: HTMLButtonElement = f.nativeElement.querySelector('button.allow');
    expect(allow.disabled).toBe(true);
  });
});
