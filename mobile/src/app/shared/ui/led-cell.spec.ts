import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { NLedCell } from './led-cell';
import type { CellVariant } from './types';

@Component({
  imports: [NLedCell],
  template: `<n-led-cell state="allow" word="Allow" [variant]="variant()" [detail]="detail()" />`,
})
class Host {
  variant = signal<CellVariant>('set');
  detail = signal<string | undefined>(undefined);
}

describe('n-led-cell', () => {
  function render(variant: CellVariant, detail?: string): HTMLElement {
    const f = TestBed.createComponent(Host);
    f.componentInstance.variant.set(variant);
    f.componentInstance.detail.set(detail);
    f.detectChanges();
    return f.nativeElement.querySelector('n-led-cell');
  }

  it('set: a filled LED and the word', () => {
    const cell = render('set');
    expect(cell.querySelector('n-led')!.classList).not.toContain('hollow');
    expect(cell.querySelector('.word')!.textContent).toBe('Allow');
    expect(cell.querySelector('.lock')).toBeNull();
  });

  it('default: a hollow LED and a faint word, told apart by shape as well as colour', () => {
    const cell = render('default');
    expect(cell.querySelector('n-led')!.classList).toContain('hollow');
    expect(cell.classList).toContain('default');
    expect(cell.getAttribute('aria-label')).toBe('Allow default');
  });

  it('timed: the time left after the word', () => {
    const cell = render('timed', '2h');
    expect(cell.querySelector('.detail')!.textContent).toBe('2h');
    expect(cell.getAttribute('aria-label')).toBe('Allow 2h');
  });

  it('locked: a lock before the LED', () => {
    const cell = render('locked');
    expect(cell.querySelector('.lock')).not.toBeNull();
    expect(cell.getAttribute('aria-label')).toBe('locked Allow');
  });
});
