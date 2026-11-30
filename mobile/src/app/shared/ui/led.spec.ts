import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { NLed } from './led';

@Component({
  imports: [NLed],
  template: `<n-led [state]="state()" [hollow]="hollow()" [blink]="blink()" />`,
})
class Host {
  state = signal<'allow' | 'ask' | 'off' | 'danger' | 'text' | 'faint'>('allow');
  hollow = signal(false);
  blink = signal(false);
}

describe('n-led', () => {
  it('carries its state as a class, hollow and blink as modifiers, and hides from assistive tech', () => {
    const f = TestBed.createComponent(Host);
    f.detectChanges();
    const led: HTMLElement = f.nativeElement.querySelector('n-led');
    expect(led.classList).toContain('allow');
    expect(led.getAttribute('aria-hidden')).toBe('true');

    f.componentInstance.state.set('danger');
    f.componentInstance.hollow.set(true);
    f.componentInstance.blink.set(true);
    f.detectChanges();
    expect(led.classList).toContain('danger');
    expect(led.classList).not.toContain('allow');
    expect(led.classList).toContain('hollow');
    expect(led.classList).toContain('blink');
  });
});
