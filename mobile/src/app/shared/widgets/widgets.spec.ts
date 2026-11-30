import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import type { WidgetRequest } from '../../core/protocol/nocturn-protocol';
import { BLOCK_CONTROLS } from './registry';
import { requestLines, WidgetRequestSheet } from './request-sheet';
import { conditionWords, watchWords } from './watch-words';

describe('a live block’s controls', () => {
  it('are a registry of their own, each kind saying what its answer is for', () => {
    expect(Object.keys(BLOCK_CONTROLS)).toEqual(['segment', 'picker', 'drill', 'action']);
    expect(BLOCK_CONTROLS['drill']).toMatchObject({ answer: 'detail', opensOnTap: true });
    expect(BLOCK_CONTROLS['action'].answer).toBe('say');
  });
});

describe('the request sheet', () => {
  it('lists every call of a request with the cell it is given and what it reaches', () => {
    const lines = requestLines([
      {
        tool: 'open-meteo_forecast',
        node: 'plugin/open-meteo/forecast',
        targets: ['home', 'work'],
        proposed: 'allow',
        held: 'off',
      },
      { tool: 'garage_open', node: 'plugin/garage/open', attended: true, proposed: 'ask', held: 'off' },
    ]);

    expect(lines[0]).toMatchObject({ cell: 'allow', reach: 'home, work' });
    expect(lines[1].how).toContain('asks you');
  });
});

describe('what a watch does, in words', () => {
  it('says its condition and every action, a kind it does not know by its name', () => {
    expect(
      watchWords({
        when: { predicate: { all: [{ value: 'status', op: 'eq', to: 'ready for pickup' }] } },
        then: [
          { notify: { title: 'Your parcel is ready', message: 'At the post office' } },
          { update_item: { status: 'open', fields: { place: 'x' } } },
          { teleport: {} },
        ],
      }),
    ).toEqual({
      when: 'status is ready for pickup',
      then: ['Notify you: Your parcel is ready', 'Update its item: status open, place', 'teleport'],
    });
    expect(conditionWords({ threshold: { value: 'price', below: 1.65 } })).toBe('price goes below 1.65');
    expect(conditionWords({ changed: { value: 'status' } })).toBe('status changes');
  });

  it('is nothing for a widget’s description', () => {
    expect(watchWords({ view: { stat: {} } })).toBeNull();
    expect(watchWords(undefined)).toBeNull();
  });
});

describe('the request sheet of a watch', () => {
  const REQ: WidgetRequest = {
    name: 'parcel-pickup',
    kind: 'watch',
    holder: 'watch:parcel-pickup',
    hash: 'h1',
    accepted: false,
    tools: [{ tool: 'http_read', node: 'builtin/http_read', targets: ['api.dhl.com'], proposed: 'allow', held: 'off' }],
  };

  function sheet(reject: string) {
    const f = TestBed.createComponent(WidgetRequestSheet);
    f.componentRef.setInput('request', REQ);
    f.componentRef.setInput('does', { when: 'status changes', then: ['Notify you: Parcel'] });
    f.componentRef.setInput('rejectLabel', reject);
    f.detectChanges();
    return f;
  }

  it('says what the watch does beside its calls', () => {
    const el: HTMLElement = sheet('Reject').nativeElement;
    const labels = [...el.querySelectorAll('n-fact .label')].map((l) => l.textContent?.trim());
    expect(labels).toEqual(['When', 'Then', 'allow']);
    expect(el.textContent).toContain('Notify you: Parcel');
  });

  it('rejects with its first half when told to, and puts off without', () => {
    const f = sheet('Reject');
    const said: string[] = [];
    f.componentInstance.reject.subscribe(() => said.push('reject'));
    f.componentInstance.later.subscribe(() => said.push('later'));
    const deny = () => [...f.nativeElement.querySelectorAll('n-answer button')][0] as HTMLButtonElement;
    expect(deny().textContent).toContain('Reject');
    deny().click();
    f.componentRef.setInput('rejectLabel', '');
    f.detectChanges();
    expect(deny().textContent).toContain('Not now');
    deny().click();
    expect(said).toEqual(['reject', 'later']);
  });
});
