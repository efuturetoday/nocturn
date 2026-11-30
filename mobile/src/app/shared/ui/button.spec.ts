import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { NButton, type ButtonKind } from './button';

@Component({
  imports: [NButton],
  template: `<button n-button [kind]="kind()" [small]="small()" [grow]="grow()">Deny</button>`,
})
class Host {
  kind = signal<ButtonKind>('secondary');
  small = signal(false);
  grow = signal<number | null>(null);
}

describe('button[n-button]', () => {
  it('draws its kind as a class and keeps the native button', () => {
    const f = TestBed.createComponent(Host);
    f.detectChanges();
    const b: HTMLButtonElement = f.nativeElement.querySelector('button');
    expect(b.classList).toContain('secondary');
    expect(b.textContent).toBe('Deny');

    f.componentInstance.kind.set('primary');
    f.componentInstance.small.set(true);
    f.detectChanges();
    expect(b.classList).toContain('primary');
    expect(b.classList).toContain('small');
  });

  it('takes its share of a row of buttons from grow', () => {
    const f = TestBed.createComponent(Host);
    f.componentInstance.grow.set(1);
    f.detectChanges();
    const b: HTMLButtonElement = f.nativeElement.querySelector('button');
    expect(b.style.flexGrow).toBe('1');
  });
});
