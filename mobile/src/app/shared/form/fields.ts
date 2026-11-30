import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { NSelect, NToggle, type Choice } from '../ui';
import { NRichText } from '../ui/rich-text';
import type { Field, FieldRenderer } from './field';

/** A free or narrowed string, a URL, a host: one line of text. */
@Component({
  selector: 'app-form-text',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <input
      [type]="type()"
      [attr.inputmode]="mode()"
      autocapitalize="off"
      autocomplete="off"
      spellcheck="false"
      [attr.maxlength]="field().property?.maxLength || null"
      [attr.aria-label]="field().label"
      [attr.aria-invalid]="!!field().problem"
      [placeholder]="placeholder()"
      [value]="field().value"
      (input)="field().set($any($event.target).value)"
    />
  `,
  styleUrl: './fields.scss',
})
export class TextField implements FieldRenderer {
  readonly field = input.required<Field>();
  protected readonly type = computed(() => (this.field().property?.format === 'uri' ? 'url' : 'text'));
  protected readonly mode = computed(() => (this.field().property?.format === 'uri' ? 'url' : null));
  protected readonly placeholder = computed(() => {
    const p = this.field().property;
    if (p?.default !== undefined) return String(p.default);
    if (p?.format === 'uri') return 'https://…';
    if (p?.format === 'hostname') return 'host.example';
    return '';
  });
}

/** An integer or a number, with its bounds as the input's. */
@Component({
  selector: 'app-form-number',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <input
      type="text"
      [attr.inputmode]="field().property?.type === 'integer' ? 'numeric' : 'decimal'"
      autocomplete="off"
      [attr.aria-label]="field().label"
      [attr.aria-invalid]="!!field().problem"
      [placeholder]="placeholder()"
      [value]="field().value"
      (input)="field().set($any($event.target).value)"
    />
  `,
  styleUrl: './fields.scss',
})
export class NumberField implements FieldRenderer {
  readonly field = input.required<Field>();
  protected readonly placeholder = computed(() => {
    const p = this.field().property;
    if (p?.default !== undefined) return String(p.default);
    if (p?.minimum !== undefined && p.maximum !== undefined) return `${p.minimum} to ${p.maximum}`;
    return '';
  });
}

/** One of a few values: the square selector; more than four, an option per line of a native list. */
@Component({
  selector: 'app-form-choice',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NSelect],
  template: `
    @if (choices().length <= 4) {
      <n-select [options]="choices()" [value]="current() || null" [label]="field().label" (valueChange)="pick($event)" />
    } @else {
      <select [attr.aria-label]="field().label" [value]="current()" (change)="pick($any($event.target).value)">
        @if (!current()) {
          <option value="" disabled selected>Choose</option>
        }
        @for (c of choices(); track c.value) {
          <option [value]="c.value" [selected]="c.value === current()">{{ c.label }}</option>
        }
      </select>
    }
  `,
  styleUrl: './fields.scss',
})
export class ChoiceField implements FieldRenderer {
  readonly field = input.required<Field>();
  protected readonly choices = computed<Choice[]>(() =>
    (this.field().property?.enum ?? []).map((v) => ({ value: v, label: v })),
  );
  /** The value, or the default that holds while none is chosen. */
  protected readonly current = computed(() => {
    const f = this.field();
    return f.value || (f.property?.default !== undefined ? String(f.property.default) : '');
  });
  protected pick(v: string | null): void {
    if (v !== null) this.field().set(v);
  }
}

/** A boolean: the square toggle, its value `true` or `false` as text. */
@Component({
  selector: 'app-form-toggle',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NToggle],
  template: `<n-toggle [checked]="on()" [label]="field().label" (checkedChange)="field().set($event ? 'true' : 'false')" />`,
  styleUrl: './fields.scss',
})
export class ToggleField implements FieldRenderer {
  readonly field = input.required<Field>();
  protected readonly on = computed(() => {
    const f = this.field();
    return (f.value || String(f.property?.default ?? 'false')) === 'true';
  });
}

/** A secret: typed in, sent once, never shown again. A stored one says so in its placeholder, and
    leaving the field empty keeps it. */
@Component({
  selector: 'app-form-secret',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <input
      type="password"
      autocapitalize="off"
      autocomplete="new-password"
      spellcheck="false"
      [attr.aria-label]="field().label"
      [placeholder]="field().secret?.stored ? 'Stored · type to replace' : 'Not set'"
      [value]="field().value"
      (input)="field().set($any($event.target).value)"
    />
  `,
  styleUrl: './fields.scss',
})
export class SecretField implements FieldRenderer {
  readonly field = input.required<Field>();
}

/** Markdown (`format: markdown`, a mail's body): the rich text editor, which keeps the Markdown; read
    only, the text as it is sent. */
@Component({
  selector: 'app-form-markdown',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NRichText],
  template: `
    <n-rich-text
      [value]="field().value"
      [label]="field().label"
      [readonly]="!!field().readonly"
      (valueChange)="field().set($event)"
    />
  `,
})
export class MarkdownField implements FieldRenderer {
  readonly field = input.required<Field>();
}
