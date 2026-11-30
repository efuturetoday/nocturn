import { TestBed } from '@angular/core/testing';
import { describe, expect, it, vi } from 'vitest';
import { FailedTurnComponent } from './failed-turn';

function render(inputs: Record<string, unknown>): { el: HTMLElement; retry: () => void; model: () => void } {
  const f = TestBed.createComponent(FailedTurnComponent);
  for (const [k, v] of Object.entries(inputs)) f.componentRef.setInput(k, v);
  const retry = vi.fn();
  const model = vi.fn();
  f.componentInstance.retry.subscribe(retry);
  f.componentInstance.chooseModel.subscribe(model);
  f.detectChanges();
  return { el: f.nativeElement as HTMLElement, retry, model };
}

describe('app-failed-turn', () => {
  it('is a FAILED line with the reason and a Retry and a Model key', () => {
    const { el, retry, model } = render({ reason: 'Not Found (404).', model: true });
    expect(el.querySelector('n-log-line .key')!.textContent).toBe('Err');
    expect(el.querySelector('n-log-line .text')!.textContent).toContain('Not Found');
    const keys = [...el.querySelectorAll<HTMLButtonElement>('.act')];
    expect(keys.map((b) => b.textContent)).toEqual(['Retry', 'Model']);
    keys[0].click();
    keys[1].click();
    expect(retry).toHaveBeenCalledTimes(1);
    expect(model).toHaveBeenCalledTimes(1);
  });

  it('offers Model only where the model is the cause, and no Retry without a message to send', () => {
    const { el } = render({ reason: 'x', canRetry: false });
    expect(el.querySelectorAll('.act')).toHaveLength(0);
  });
});
