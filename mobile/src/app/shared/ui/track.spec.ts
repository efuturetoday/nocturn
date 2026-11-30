import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { NTrack } from './track';

@Component({ imports: [NTrack], template: `<n-track [value]="value()" />` })
class Host {
  value = signal(0.58);
}

describe('n-track', () => {
  it('fills the share it is given, clamped to 0..100 %', () => {
    const f = TestBed.createComponent(Host);
    f.detectChanges();
    const track: HTMLElement = f.nativeElement.querySelector('n-track');
    expect(track.querySelector('i')!.style.width).toBe('58%');
    expect(track.getAttribute('aria-valuenow')).toBe('58');

    f.componentInstance.value.set(3);
    f.detectChanges();
    expect(track.querySelector('i')!.style.width).toBe('100%');
    f.componentInstance.value.set(-1);
    f.detectChanges();
    expect(track.querySelector('i')!.style.width).toBe('0%');
  });
});
