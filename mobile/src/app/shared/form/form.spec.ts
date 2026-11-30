import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import type { FormSchema } from '../../core/protocol/nocturn-protocol';
import { fieldOrder, filledValues, formProblems } from './check';
import { FormComponent } from './form';
import { fieldKind } from './registry';

const SCHEMA: FormSchema = {
  type: 'object',
  properties: {
    radius: { type: 'integer', title: 'Radius (km)', minimum: 1, maximum: 25, default: 5 },
    fuel: { type: 'string', enum: ['e5', 'e10', 'diesel'] },
    server: { type: 'string', format: 'uri', title: 'Server' },
    open: { type: 'boolean', title: 'Only open ones' },
  },
  required: ['fuel', 'server'],
};

describe('form checks', () => {
  it('asks for what is required and refuses what a property refuses, as internal/form does', () => {
    expect(formProblems(SCHEMA, {})).toEqual({ fuel: 'Required.', server: 'Required.' });
    expect(formProblems(SCHEMA, { fuel: 'lpg', server: 'ftp://x', radius: '2.5' })).toEqual({
      fuel: 'One of e5, e10, diesel.',
      server: 'An http(s) address.',
      radius: 'A whole number.',
    });
    expect(formProblems(SCHEMA, { fuel: 'e5', server: 'https://x.example', radius: '25' })).toEqual({});
  });

  it('sends only what is filled in, so a default holds', () => {
    expect(filledValues({ radius: ' ', fuel: ' e5 ' })).toEqual({ fuel: 'e5' });
  });
});

describe('app-form', () => {
  it('draws each property by its kind, labelled, and a secret as a write-only field', () => {
    const f = TestBed.createComponent(FormComponent);
    f.componentRef.setInput('schema', SCHEMA);
    f.componentRef.setInput('secrets', [{ name: 'apikey', label: 'API key', stored: true }]);
    f.detectChanges();
    const el = f.nativeElement as HTMLElement;

    expect([...el.querySelectorAll('.label')].map((l) => l.textContent!.trim().replace(/\s*·$/, ''))).toEqual([
      'fuel',
      'Server',
      'Only open ones',
      'Radius (km)',
      'API key',
    ]);
    expect(el.querySelector('n-select')).toBeTruthy();
    expect(el.querySelector('n-toggle')).toBeTruthy();
    const secret = el.querySelector<HTMLInputElement>('input[type=password]')!;
    expect(secret.value).toBe('');
    expect(secret.placeholder).toContain('Stored');
  });

  it('writes what is typed into its values', () => {
    const f = TestBed.createComponent(FormComponent);
    f.componentRef.setInput('schema', SCHEMA);
    f.detectChanges();
    const input = (f.nativeElement as HTMLElement).querySelector<HTMLInputElement>('input[type=url]')!;
    input.value = 'https://hass.example';
    input.dispatchEvent(new Event('input'));

    expect(f.componentInstance.values()).toEqual({ server: 'https://hass.example' });
  });

  it('picks a field kind by the first registry entry that matches', () => {
    const base = { name: 'x', label: 'x', required: false, value: '', problem: null, set: () => {} };
    expect(fieldKind({ ...base, property: { type: 'number' } }).name).toBe('number');
    expect(fieldKind({ ...base, secret: { stored: false } }).name).toBe('secret');
    expect(fieldKind({ ...base, property: { type: 'string', format: 'hostname' } }).name).toBe('text');
    expect(fieldKind({ ...base, property: { type: 'string', format: 'markdown' } }).name).toBe('markdown');
  });
});

describe('the order of a form’s fields', () => {
  it('follows the schema’s order, then puts the required first and the rest by name', () => {
    expect(
      fieldOrder({
        type: 'object',
        properties: { b: { type: 'string' }, a: { type: 'string' }, url: { type: 'string' }, c: { type: 'string' } },
        required: ['c'],
        order: ['url', 'b'],
      }),
    ).toEqual(['url', 'b', 'c', 'a']);
  });
});
