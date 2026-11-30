import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { NSectionHead } from './section-head';

@Component({
  imports: [NSectionHead],
  template: `<n-section-head label="Recent runs" [count]="count()" [link]="link()" (follow)="followed = followed + 1" />`,
})
class Host {
  count = signal<string | undefined>('4 lines');
  link = signal<string | undefined>(undefined);
  followed = 0;
}

describe('n-section-head', () => {
  it('shows the label and a count', () => {
    const f = TestBed.createComponent(Host);
    f.detectChanges();
    const el: HTMLElement = f.nativeElement;
    expect(el.querySelector('h2')!.textContent).toBe('Recent runs');
    expect(el.querySelector('.count')!.textContent).toBe('4 lines');
  });

  it('a link replaces the count and emits follow', () => {
    const f = TestBed.createComponent(Host);
    f.componentInstance.link.set('All runs');
    f.detectChanges();
    const link: HTMLButtonElement = f.nativeElement.querySelector('button.link');
    expect(f.nativeElement.querySelector('.count')).toBeNull();
    link.click();
    expect(f.componentInstance.followed).toBe(1);
  });
});
