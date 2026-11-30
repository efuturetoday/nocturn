import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { NLogLine } from './log-line';

@Component({
  imports: [NLogLine],
  template: `<n-log-line
    [key]="wait() ? 'Wait' : 'OK'"
    text="read immich.app · listed 6 stacks"
    duration="4.2s"
    [wait]="wait()"
    (review)="reviews = reviews + 1"
    (click)="opens = opens + 1"
  />`,
})
class Host {
  wait = signal(false);
  reviews = 0;
  opens = 0;
}

@Component({
  imports: [NLogLine],
  template: `<n-log-line still key="06:13" text="DONE · alice" /><n-log-line still key="Err" role="alert" text="failed" />`,
})
class StillHost {}

describe('n-log-line', () => {
  it('is a button by default, a still line (a readout) is none and can name its own role', () => {
    const plain = TestBed.createComponent(Host);
    plain.detectChanges();
    const line: HTMLElement = plain.nativeElement.querySelector('n-log-line');
    expect(line.getAttribute('role')).toBe('button');
    expect(line.getAttribute('tabindex')).toBe('0');

    const f = TestBed.createComponent(StillHost);
    f.detectChanges();
    const [readout, error] = f.nativeElement.querySelectorAll('n-log-line') as NodeListOf<HTMLElement>;
    expect(readout.classList).toContain('still');
    expect(readout.hasAttribute('role')).toBe(false);
    expect(readout.hasAttribute('tabindex')).toBe(false);
    expect(error.getAttribute('role')).toBe('alert');
    expect(error.hasAttribute('tabindex')).toBe(false);
  });

  it('shows key, text and duration, and opens on a tap', () => {
    const f = TestBed.createComponent(Host);
    f.detectChanges();
    const line: HTMLElement = f.nativeElement.querySelector('n-log-line');
    expect(line.querySelector('.key')!.textContent).toBe('OK');
    expect(line.querySelector('.duration')!.textContent).toBe('4.2s');
    expect(line.querySelector('.review')).toBeNull();
    line.click();
    expect(f.componentInstance.opens).toBe(1);
  });

  it('a waiting line ends in REVIEW, which does not also open the line', () => {
    const f = TestBed.createComponent(Host);
    f.componentInstance.wait.set(true);
    f.detectChanges();
    const line: HTMLElement = f.nativeElement.querySelector('n-log-line');
    expect(line.classList).toContain('wait');
    expect(line.querySelector('.duration')).toBeNull();
    (line.querySelector('.review') as HTMLButtonElement).click();
    expect(f.componentInstance.reviews).toBe(1);
    expect(f.componentInstance.opens).toBe(0);
  });
});

// The REVIEW key is drawn 32px tall; a tap target is never under 44pt. jsdom lays nothing out, so the
// rule is read from the component's own stylesheet as Angular puts it into the document.
describe('n-log-line REVIEW key', () => {
  it('reaches a 44px target around its 32px key', () => {
    const f = TestBed.createComponent(Host);
    f.componentInstance.wait.set(true);
    f.detectChanges();
    const css = [...document.querySelectorAll('style')].map((s) => s.textContent ?? '').join('\n');
    const key = /\.review\[[^\]]*\]\s*\{[^}]*min-height:\s*(\d+)px/.exec(css);
    const reach = /\.review\[[^\]]*\]::before\s*\{[^}]*inset:\s*-(\d+)px 0/.exec(css);
    expect(key, 'the key keeps its drawn height').not.toBeNull();
    expect(reach, 'the key has a hit area beyond what is drawn').not.toBeNull();
    expect(Number(key![1]) + 2 * Number(reach![1])).toBeGreaterThanOrEqual(44);
  });
});
