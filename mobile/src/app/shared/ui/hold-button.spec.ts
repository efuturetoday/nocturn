import { Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { HOLD_MS, NHoldButton } from './hold-button';

@Component({ imports: [NHoldButton], template: `<n-hold-button (held)="held = held + 1" />` })
class Host {
  held = 0;
}

function press(b: HTMLElement, type: string): void {
  const e = new Event(type, { bubbles: true, cancelable: true });
  Object.assign(e, { button: 0, pointerType: 'touch' });
  b.dispatchEvent(e);
}

describe('n-hold-button', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  function render() {
    const f = TestBed.createComponent(Host);
    f.detectChanges();
    return { f, button: f.nativeElement.querySelector('button') as HTMLButtonElement };
  }

  it('allows only after the whole hold time of contact', () => {
    const { f, button } = render();
    expect(button.textContent!.trim()).toBe('Hold to allow');
    press(button, 'pointerdown');
    f.detectChanges();
    expect(button.classList).toContain('holding');

    vi.advanceTimersByTime(HOLD_MS - 1);
    expect(f.componentInstance.held).toBe(0);
    vi.advanceTimersByTime(1);
    expect(f.componentInstance.held).toBe(1);
    f.detectChanges();
    expect(button.classList).not.toContain('holding');
  });

  it('letting go early commits nothing and resets the bar at once', () => {
    const { f, button } = render();
    press(button, 'pointerdown');
    vi.advanceTimersByTime(HOLD_MS / 2);
    press(button, 'pointerup');
    f.detectChanges();
    expect(button.classList).not.toContain('holding');
    vi.advanceTimersByTime(HOLD_MS * 2);
    expect(f.componentInstance.held).toBe(0);
  });

  it('the label never changes while held', () => {
    const { f, button } = render();
    press(button, 'pointerdown');
    vi.advanceTimersByTime(HOLD_MS / 2);
    f.detectChanges();
    expect(button.textContent!.trim()).toBe('Hold to allow');
  });

  it('holds from the keyboard too, and ignores key repeat', () => {
    const { f, button } = render();
    button.dispatchEvent(new KeyboardEvent('keydown', { key: ' ' }));
    vi.advanceTimersByTime(HOLD_MS / 2);
    button.dispatchEvent(new KeyboardEvent('keydown', { key: ' ', repeat: true }));
    vi.advanceTimersByTime(HOLD_MS / 2);
    expect(f.componentInstance.held).toBe(1);
  });
});
