import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { NPageBody, type PageBodyEnd } from './page-body';

@Component({
  imports: [NPageBody],
  template: `<n-page-body class="mine" [measure]="measure()" [end]="end()" [fill]="fill()"><p>Rows</p></n-page-body>`,
})
class Host {
  measure = signal<'reading' | 'wide'>('reading');
  end = signal<PageBodyEnd>('page');
  fill = signal(false);
}

function body(f: { nativeElement: HTMLElement }): HTMLElement {
  return f.nativeElement.querySelector('n-page-body')!;
}

describe('n-page-body', () => {
  it('is the reading column by default and keeps the page its own classes', () => {
    const f = TestBed.createComponent(Host);
    f.detectChanges();
    const b = body(f);
    expect(b.textContent).toContain('Rows');
    expect([...b.classList].filter((c) => !c.startsWith('ng-'))).toEqual(['mine']);
  });

  it('says its variants as classes on itself, one at a time', () => {
    const f = TestBed.createComponent(Host);
    f.componentInstance.measure.set('wide');
    f.componentInstance.fill.set(true);
    f.componentInstance.end.set('screen');
    f.detectChanges();
    const b = body(f);
    expect(b.classList).toContain('wide');
    expect(b.classList).toContain('fill');
    expect(b.classList).toContain('end-screen');
    expect(b.classList).toContain('mine');

    f.componentInstance.end.set('foot');
    f.detectChanges();
    expect(b.classList).toContain('end-foot');
    expect(b.classList).not.toContain('end-screen');

    f.componentInstance.end.set('none');
    f.detectChanges();
    expect(b.classList).toContain('end-none');
    expect(b.classList).not.toContain('end-foot');
  });
});
