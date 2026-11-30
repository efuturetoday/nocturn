import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { NOptions } from './options';

@Component({ imports: [NOptions], template: `<n-options [options]="options" [(value)]="value" label="Model" />` })
class Host {
  options = [
    { value: 'quick', label: 'Quick', sub: 'Small questions, lowest cost' },
    { value: 'standard', label: 'Standard', sub: 'The default' },
  ];
  value = signal<string | null>('standard');
}

describe('n-options', () => {
  it('marks one option and takes another on a tap', () => {
    const f = TestBed.createComponent(Host);
    f.detectChanges();
    const rows = [...f.nativeElement.querySelectorAll('button')] as HTMLButtonElement[];
    expect(rows[1].classList).toContain('on');
    expect(rows[0].querySelector('.sub')!.textContent).toBe('Small questions, lowest cost');
    rows[0].click();
    f.detectChanges();
    expect(f.componentInstance.value()).toBe('quick');
    expect(rows[0].getAttribute('aria-checked')).toBe('true');
    expect(rows[1].getAttribute('aria-checked')).toBe('false');
  });
});
