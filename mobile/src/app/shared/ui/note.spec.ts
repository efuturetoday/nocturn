import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { NNote } from './note';

@Component({ imports: [NNote], template: `<n-note [tone]="tone()"><b>No code on screen?</b> Run it.</n-note>` })
class Host {
  tone = signal<'info' | 'ask' | 'danger'>('info');
}

describe('n-note', () => {
  it('an info note has a hollow faint LED and no alert role', () => {
    const f = TestBed.createComponent(Host);
    f.detectChanges();
    const note: HTMLElement = f.nativeElement.querySelector('n-note');
    expect(note.querySelector('n-led')!.classList).toContain('hollow');
    expect(note.querySelector('n-led')!.classList).toContain('faint');
    expect(note.getAttribute('role')).toBeNull();
    expect(note.textContent).toContain('No code on screen?');
  });

  it('a danger note is an alert with a danger LED', () => {
    const f = TestBed.createComponent(Host);
    f.componentInstance.tone.set('danger');
    f.detectChanges();
    const note: HTMLElement = f.nativeElement.querySelector('n-note');
    expect(note.classList).toContain('danger');
    expect(note.getAttribute('role')).toBe('alert');
    expect(note.querySelector('n-led')!.classList).toContain('danger');
  });
});
