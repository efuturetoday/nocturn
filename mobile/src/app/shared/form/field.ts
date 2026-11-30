import type { InputSignal } from '@angular/core';
import type { FormProperty } from '../../core/protocol/nocturn-protocol';

/** What a string holds: a form's formats (internal/form: uri, hostname), or one a tool's schema
    says (agentkit: markdown, email), which the call editor hands the registry. */
export type FieldFormat = NonNullable<FormProperty['format']> | 'markdown' | 'email' | (string & {});

/** A field's typed property: a form's, or a tool's string with its format. */
export type FieldProperty = Omit<FormProperty, 'format'> & { format?: FieldFormat };

/** One field of a form as a renderer draws it: what it is called, what it holds, how to change it. */
export interface Field {
  name: string;
  label: string;
  /** The property's description, a line under the field. */
  hint?: string;
  required: boolean;
  /** The value as text (a form's values travel as text, internal/form). */
  value: string;
  /** What is wrong with the value, if anything. */
  problem: string | null;
  set: (value: string) => void;
  /** The typed property this field is, for every field but a secret. */
  property?: FieldProperty;
  /** A secret: its value is written, never read back; `stored` says one is held. */
  secret?: { stored: boolean };
  /** Shown, not edited (a draft once answered). A renderer that has a reading form draws it. */
  readonly?: boolean;
}

/** What a field renderer is: a component handed its field, nothing else. */
export interface FieldRenderer {
  readonly field: InputSignal<Field>;
}
