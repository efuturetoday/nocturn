import { ChangeDetectionStrategy, Component, computed, input, model } from '@angular/core';
import { NgComponentOutlet } from '@angular/common';
import type { FormSchema } from '../../core/protocol/nocturn-protocol';
import { fieldOrder, formProblems } from './check';
import type { Field } from './field';
import { fieldKind } from './registry';

/** A secret a form asks for beside its typed values (a plugin's credential): named, labelled, and
    whether a value is already stored. Its value is never part of what the form is handed. */
export interface FormSecret {
  name: string;
  label?: string;
  hint?: string;
  stored: boolean;
}

/**
 * The one form of the app: it draws an internal/form schema (a widget template's parameters, a
 * plugin's settings), field by field through `FORM_FIELDS`, each with its label in cap above it, its
 * description under it and what is wrong with it in a line of its own. Typed fields only: there is
 * no free paragraph, no nesting, nothing the schema does not declare. Values are text, as they
 * travel; `secrets` add write-only fields after the typed ones.
 *
 * It holds no state of its own beyond what it is bound to: `[(values)]`, `[(secretValues)]`. Whether
 * the form can be sent is `formProblems(schema, values)`, the same check it draws.
 */
@Component({
  selector: 'app-form',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NgComponentOutlet],
  template: `
    @for (f of fields(); track f.name) {
      <div class="field" [class.inline]="inline(f)">
        <label class="label" [attr.for]="null">
          {{ f.label }}
          @if (f.required) {
            <span class="req" aria-label="required">·</span>
          }
        </label>
        <ng-container [ngComponentOutlet]="renderer(f)" [ngComponentOutletInputs]="{ field: f }" />
        @if (f.problem) {
          <p class="why" role="alert">{{ f.problem }}</p>
        } @else if (f.hint) {
          <p class="hint">{{ f.hint }}</p>
        }
      </div>
    } @empty {
      <p class="hint">Nothing to fill in.</p>
    }
  `,
  styleUrl: './form.scss',
})
export class FormComponent {
  readonly schema = input<FormSchema | null | undefined>(null);
  readonly values = model<Record<string, string>>({});
  readonly secrets = input<readonly FormSecret[]>([]);
  readonly secretValues = model<Record<string, string>>({});
  /** Show what is wrong only once the person tried: set it after a first press of the primary. */
  readonly showProblems = input(true);

  private readonly problems = computed(() => formProblems(this.schema(), this.values()));

  protected readonly fields = computed<Field[]>(() => {
    const s = this.schema();
    const values = this.values();
    const problems = this.showProblems() ? this.problems() : {};
    const typed: Field[] = s
      ? fieldOrder(s).map((name) => {
          const p = s.properties[name];
          return {
            name,
            label: p.title || name,
            hint: p.description,
            required: !!s.required?.includes(name) && p.default === undefined,
            value: values[name] ?? '',
            problem: problems[name] ?? null,
            property: p,
            set: (v: string) => this.values.update((all) => ({ ...all, [name]: v })),
          };
        })
      : [];
    const secretValues = this.secretValues();
    const secret: Field[] = this.secrets().map((c) => ({
      name: `secret:${c.name}`,
      label: c.label || c.name,
      hint: c.hint,
      required: false,
      value: secretValues[c.name] ?? '',
      problem: null,
      secret: { stored: c.stored },
      set: (v: string) => this.secretValues.update((all) => ({ ...all, [c.name]: v })),
    }));
    return [...typed, ...secret];
  });

  protected renderer(f: Field) {
    return fieldKind(f).renderer;
  }

  protected inline(f: Field): boolean {
    return fieldKind(f).name === 'toggle';
  }
}
