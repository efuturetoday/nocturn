import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { NKey } from './key';

@Component({ imports: [NKey], template: `<button n-key [tone]="tone()" aria-label="Voice">V</button>` })
class Host {
  tone = signal<'plain' | 'inverted' | 'lit' | 'bare'>('plain');
}

describe('button[n-key]', () => {
  it('draws its tone as a class', () => {
    const f = TestBed.createComponent(Host);
    f.detectChanges();
    const k: HTMLButtonElement = f.nativeElement.querySelector('button');
    expect(k.classList).toContain('plain');
    f.componentInstance.tone.set('inverted');
    f.detectChanges();
    expect(k.classList).toContain('inverted');
    expect(k.classList).not.toContain('plain');
  });
});
