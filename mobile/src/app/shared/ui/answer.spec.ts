import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { NAnswer } from './answer';
import { HOLD_MS } from './hold-button';

@Component({
  imports: [NAnswer],
  template: `<n-answer [disabled]="off()" (deny)="denied = denied + 1" (allow)="allowed = allowed + 1" />`,
})
class Host {
  off = signal(false);
  denied = 0;
  allowed = 0;
}

function press(b: HTMLElement, type: string): void {
  const e = new Event(type, { bubbles: true, cancelable: true });
  Object.assign(e, { button: 0, pointerType: 'touch' });
  b.dispatchEvent(e);
}

describe('n-answer', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  function render() {
    const f = TestBed.createComponent(Host);
    f.detectChanges();
    const el: HTMLElement = f.nativeElement;
    return {
      f,
      el,
      deny: el.querySelector('button.deny') as HTMLButtonElement,
      hold: el.querySelector('n-hold-button button') as HTMLButtonElement,
    };
  }

  it('is one segment: Deny then Hold to allow, side by side in one group', () => {
    const { el, deny, hold } = render();
    const group = el.querySelector('n-answer')!;
    expect(group.getAttribute('role')).toBe('group');
    expect(deny.textContent!.trim()).toBe('Deny');
    expect(hold.textContent!.trim()).toBe('Hold to allow');
    expect(deny.compareDocumentPosition(hold) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it('Deny is a tap; allow only after the whole hold', () => {
    const { f, deny, hold } = render();
    deny.click();
    expect(f.componentInstance.denied).toBe(1);
    press(hold, 'pointerdown');
    vi.advanceTimersByTime(HOLD_MS - 1);
    expect(f.componentInstance.allowed).toBe(0);
    vi.advanceTimersByTime(1);
    expect(f.componentInstance.allowed).toBe(1);
  });

  it('disabled, both halves wait', () => {
    const { f, deny, hold } = render();
    f.componentInstance.off.set(true);
    f.detectChanges();
    expect(deny.disabled).toBe(true);
    expect(hold.disabled).toBe(true);
  });
});
