import type { Type } from '@angular/core';
import type { Field, FieldRenderer } from './field';
import { ChoiceField, MarkdownField, NumberField, SecretField, TextField, ToggleField } from './fields';

/** A kind of form field: which fields it draws, and the component that draws them. */
export interface FieldKind {
  name: string;
  matches: (f: Field) => boolean;
  renderer: Type<FieldRenderer>;
}

/**
 * Every kind of field the form draws, tried in order; the first that matches a field draws it. The
 * one place a field kind is named: a new one (a date, say, once internal/form has it) is a renderer
 * and a line here. A field no kind matches is drawn as text, which the daemon checks again anyway.
 */
export const FORM_FIELDS: readonly FieldKind[] = [
  { name: 'secret', matches: (f) => !!f.secret, renderer: SecretField },
  { name: 'choice', matches: (f) => !!f.property?.enum?.length, renderer: ChoiceField },
  { name: 'markdown', matches: (f) => f.property?.format === 'markdown', renderer: MarkdownField },
  { name: 'toggle', matches: (f) => f.property?.type === 'boolean', renderer: ToggleField },
  {
    name: 'number',
    matches: (f) => f.property?.type === 'integer' || f.property?.type === 'number',
    renderer: NumberField,
  },
  { name: 'text', matches: () => true, renderer: TextField },
];

/** The kind that draws a field. */
export function fieldKind(f: Field): FieldKind {
  return FORM_FIELDS.find((k) => k.matches(f)) ?? FORM_FIELDS[FORM_FIELDS.length - 1];
}
