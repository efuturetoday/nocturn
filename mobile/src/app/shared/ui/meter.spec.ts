import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { NMeter } from './meter';

@Component({ imports: [NMeter], template: `<n-meter [level]="level()" readout="−18 dB" />` })
class Host {
  level = signal(0.5);
}

describe('n-meter', () => {
  it('lights whole segments from the left up to the level', () => {
    const f = TestBed.createComponent(Host);
    f.detectChanges();
    const el: HTMLElement = f.nativeElement.querySelector('n-meter');
    expect(el.querySelectorAll('i').length).toBe(28);
    expect(el.querySelectorAll('i.on').length).toBe(14);
    expect(el.querySelector('.readout')!.textContent).toBe('−18 dB');

    f.componentInstance.level.set(2);
    f.detectChanges();
    expect(el.querySelectorAll('i.on').length).toBe(28);
  });
});
