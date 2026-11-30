import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { NState } from './state';

@Component({
  imports: [NState],
  template: `<n-state [kind]="kind()" [title]="title()" [text]="text()" [rows]="3" (retry)="retries = retries + 1" />`,
})
class Host {
  kind = signal<'loading' | 'empty' | 'error'>('loading');
  title = signal('');
  text = signal<string | undefined>(undefined);
  retries = 0;
}

describe('n-state', () => {
  it('loading: flat bars, as many pairs as rows', () => {
    const f = TestBed.createComponent(Host);
    f.detectChanges();
    expect(f.nativeElement.querySelectorAll('.bars').length).toBe(3);
    expect(f.nativeElement.querySelector('[role=progressbar]')).not.toBeNull();
  });

  it('empty: [ 0 ], a title, and how something will appear', () => {
    const f = TestBed.createComponent(Host);
    f.componentInstance.kind.set('empty');
    f.componentInstance.title.set('No reminders');
    f.componentInstance.text.set('Ask in a chat: “remind me on Thursday at nine”.');
    f.detectChanges();
    const el: HTMLElement = f.nativeElement;
    expect(el.querySelector('.mark')!.textContent).toBe('[ 0 ]');
    expect(el.querySelector('.title')!.textContent).toBe('No reminders');
    expect(el.querySelector('.text')!.textContent).toContain('remind me');
  });

  it('error: what failed, and TRY AGAIN emits retry', () => {
    const f = TestBed.createComponent(Host);
    f.componentInstance.kind.set('error');
    f.componentInstance.title.set('Could not load the catalog.');
    f.detectChanges();
    const el: HTMLElement = f.nativeElement;
    expect(el.querySelector('n-note')!.getAttribute('role')).toBe('alert');
    expect(el.textContent).toContain('Could not load the catalog.');
    (el.querySelector('button') as HTMLButtonElement).click();
    expect(f.componentInstance.retries).toBe(1);
  });
});
