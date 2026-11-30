import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { NSearch } from './search';

@Component({
  imports: [NSearch],
  template: `<n-search placeholder="Search chats" [(value)]="query" />`,
})
class Host {
  query = signal('');
}

describe('n-search', () => {
  it('is one labelled search field with a glyph, and no clear key while empty', () => {
    const f = TestBed.createComponent(Host);
    f.detectChanges();
    const input: HTMLInputElement = f.nativeElement.querySelector('input');
    expect(input.type).toBe('search');
    expect(input.getAttribute('aria-label')).toBe('Search chats');
    expect(input.placeholder).toBe('Search chats');
    expect(f.nativeElement.querySelector('svg')).not.toBeNull();
    expect(f.nativeElement.querySelector('button[n-clear]')).toBeNull();
  });

  it('writes what is typed through, and its clear key empties it and keeps the caret in the field', () => {
    const f = TestBed.createComponent(Host);
    f.detectChanges();
    const input: HTMLInputElement = f.nativeElement.querySelector('input');
    input.value = 'lisbon';
    input.dispatchEvent(new Event('input'));
    f.detectChanges();
    expect(f.componentInstance.query()).toBe('lisbon');

    const clear: HTMLButtonElement = f.nativeElement.querySelector('button[n-clear]');
    expect(clear.getAttribute('aria-label')).toBe('Clear search chats');
    // Pressing it does not take the focus from the field.
    const down = new Event('pointerdown', { cancelable: true });
    clear.dispatchEvent(down);
    expect(down.defaultPrevented).toBe(true);
    clear.click();
    f.detectChanges();
    expect(f.componentInstance.query()).toBe('');
    expect(input.value).toBe('');
    expect(document.activeElement === input || !document.body.contains(input)).toBe(true);
    expect(f.nativeElement.querySelector('button[n-clear]')).toBeNull();
  });
});
