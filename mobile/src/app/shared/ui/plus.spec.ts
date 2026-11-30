import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { NPlus } from './plus';

describe('NPlus', () => {
  it('is the lucide plus, hidden from a screen reader (its key or row says what it adds)', () => {
    const f = TestBed.createComponent(NPlus);
    f.detectChanges();
    const host = f.nativeElement as HTMLElement;
    expect(host.getAttribute('aria-hidden')).toBe('true');
    expect(host.querySelector('svg.lucide')).not.toBeNull();
  });
});
