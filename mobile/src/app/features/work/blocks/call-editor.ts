import {
  ChangeDetectionStrategy,
  Component,
  booleanAttribute,
  computed,
  effect,
  input,
  output,
  signal,
  untracked,
  type Type,
} from '@angular/core';
import { NgComponentOutlet } from '@angular/common';
import { LucideX } from '@lucide/angular';
import type { WorkCall } from '../../../core/protocol/nocturn-protocol';
import { fieldKind, type Field } from '../../../shared/form';
import { NToggle } from '../../../shared/ui';
import { CallFiles } from './call-files';
import { argsOf, chipsFrom, fieldsOf, looksLikeAddress, sameArgs, type CallField, type FileArg } from './call-form';

/** What the editor holds: the arguments as they would be sent, whether they differ from the draft's,
    and why they cannot be sent yet. */
export interface CallEdit {
  json: string;
  edited: boolean;
  problem: string | null;
}

/**
 * A parked call as an editor built from the tool's input schema (`call-form.ts`): one field per
 * argument (the page's title already names the tool and what the gate asked about). A list of strings
 * is chips (addresses where the schema says so), a list of files rows under the body (`call-files.ts`:
 * what each would be when sent, as the daemon reads it; remove one, add one), a string a field or a
 * text area, or, where its
 * format is one the field registry has a kind for (`FORM_FIELDS`: Markdown), that kind's renderer,
 * which knows no tool: a mail's body is rich text because its schema says Markdown. Read-only once
 * answered. Why the arguments cannot be sent as they stand travels with each edit (`CallEdit.problem`)
 * and the page says it once, beside the key it holds back.
 *
 * Backspace in a list's empty input first marks its last chip and only a second one removes it, so a
 * stray key on a phone never takes a whole address away unseen.
 */
@Component({
  selector: 'app-call-editor',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NToggle, LucideX, NgComponentOutlet, CallFiles],
  template: `
    @for (f of fields(); track f.key; let i = $index) {
      <div class="field">
        <span class="label">{{ f.label }}</span>
        @switch (f.kind) {
          @case ('chips') {
            <div class="chips" [class.off]="readonly()">
              @for (c of f.values; track $index; let j = $index) {
                <span class="chip" [class.odd]="f.email && !address(c)" [class.marked]="isMarked(i, j)">
                  {{ c }}
                  @if (!readonly()) {
                    <button type="button" [attr.aria-label]="'Remove ' + c" (click)="dropChip(i, j)">
                      <svg lucideX [size]="14" aria-hidden="true" />
                    </button>
                  }
                </span>
              }
              @if (!readonly()) {
                <input
                  type="text"
                  [attr.inputmode]="f.email ? 'email' : null"
                  autocapitalize="off"
                  autocomplete="off"
                  spellcheck="false"
                  [placeholder]="f.values.length ? '' : f.email ? 'name@example.com' : 'Add'"
                  [attr.aria-label]="'Add to ' + f.label"
                  (keydown)="chipKey(i, $event)"
                  (blur)="leaveChips(i, $any($event.target))"
                />
              }
            </div>
          }
          @case ('text') {
            @if (registered()[i]; as r) {
              <ng-container [ngComponentOutlet]="r.renderer" [ngComponentOutletInputs]="r.inputs" />
            } @else if (f.long) {
              <textarea
                rows="7"
                [value]="f.value"
                [readOnly]="readonly()"
                [attr.aria-label]="f.label"
                (input)="setValue(i, $any($event.target).value)"
              ></textarea>
            } @else {
              <input
                type="text"
                [value]="f.value"
                [readOnly]="readonly()"
                [attr.aria-label]="f.label"
                (input)="setValue(i, $any($event.target).value)"
              />
            }
          }
          @case ('number') {
            <input
              type="text"
              inputmode="decimal"
              [value]="f.value"
              [readOnly]="readonly()"
              [attr.aria-label]="f.label"
              (input)="setValue(i, $any($event.target).value)"
            />
          }
          @case ('files') {
            <app-call-files
              [files]="f.values"
              [item]="item()"
              [ws]="ws()"
              [readonly]="readonly()"
              [label]="f.label"
              (changed)="setFiles(i, $event)"
            />
          }
          @case ('bool') {
            <n-toggle [checked]="f.value" [disabled]="readonly()" (checkedChange)="setBool(i, $event)" />
          }
          @case ('raw') {
            <textarea
              class="mono"
              rows="4"
              spellcheck="false"
              [value]="f.value"
              [readOnly]="readonly()"
              [attr.aria-label]="f.label || 'Arguments'"
              (input)="setValue(i, $any($event.target).value)"
            ></textarea>
          }
        }
      </div>
    }
  `,
  styleUrl: './call-editor.scss',
})
export class CallEditor {
  readonly call = input.required<WorkCall>();
  readonly readonly = input(false, { transform: booleanAttribute });
  /** The draft the call is, and its workspace: what a list of files asks the daemon about. */
  readonly item = input('');
  readonly ws = input('');
  readonly edit = output<CallEdit>();

  protected readonly fields = signal<CallField[]>([]);
  /** The chip a first Backspace marked, which a second one removes. */
  private readonly marked = signal<{ field: number; chip: number } | null>(null);

  constructor() {
    // A new call (another draft, or the daemon's answer) starts the form over.
    effect(() => {
      const c = this.call();
      untracked(() => {
        this.fields.set(fieldsOf(c.schema, c.args));
        this.marked.set(null);
      });
    });
  }

  /** Per field, the field registry's renderer where it draws that string its own way, else null. */
  protected readonly registered = computed(() => {
    const off = this.readonly();
    return this.fields().map((f, i) => {
      if (f.kind !== 'text' || !f.format) return null;
      const field: Field = {
        name: f.key,
        label: f.label,
        hint: f.hint,
        required: f.required,
        value: f.value,
        problem: null,
        set: (v) => this.setValue(i, v),
        property: { type: 'string', format: f.format },
        readonly: off,
      };
      const kind = fieldKind(field);
      return kind.name === 'text' ? null : { renderer: kind.renderer as Type<unknown>, inputs: { field } };
    });
  });

  protected address(s: string): boolean {
    return looksLikeAddress(s);
  }

  protected setValue(i: number, value: string): void {
    this.change(i, (f) => (f.kind === 'chips' || f.kind === 'bool' || f.kind === 'files' ? f : { ...f, value }));
  }

  /** A list of files changed: one removed, or one added from the phone. Either is an edit. */
  protected setFiles(i: number, values: FileArg[]): void {
    this.change(i, (f) => (f.kind === 'files' ? { ...f, values } : f));
  }

  protected setBool(i: number, value: boolean): void {
    this.change(i, (f) => (f.kind === 'bool' ? { ...f, value } : f));
  }

  protected isMarked(i: number, j: number): boolean {
    const m = this.marked();
    return m?.field === i && m.chip === j;
  }

  protected chipKey(i: number, e: KeyboardEvent): void {
    const el = e.target as HTMLInputElement;
    const f = this.fields()[i];
    const last = f.kind === 'chips' ? f.values.length - 1 : -1;
    if (e.key === 'Enter' || e.key === ',' || e.key === ';' || (e.key === ' ' && el.value.trim())) {
      e.preventDefault();
      this.marked.set(null);
      this.addChips(i, el);
    } else if (e.key === 'Backspace' && !el.value && last >= 0) {
      e.preventDefault();
      if (this.isMarked(i, last)) this.dropChip(i, last);
      else this.marked.set({ field: i, chip: last });
    } else {
      this.marked.set(null);
    }
  }

  /** Leaving a list's input takes what was typed in it and lets go of a marked chip. */
  protected leaveChips(i: number, el: HTMLInputElement): void {
    this.marked.set(null);
    this.addChips(i, el);
  }

  protected addChips(i: number, el: HTMLInputElement): void {
    const add = chipsFrom(el.value);
    el.value = '';
    if (!add.length) return;
    this.change(i, (f) => (f.kind === 'chips' ? { ...f, values: [...f.values, ...add] } : f));
  }

  protected dropChip(i: number, j: number): void {
    this.marked.set(null);
    this.change(i, (f) => (f.kind === 'chips' ? { ...f, values: f.values.filter((_, k) => k !== j) } : f));
  }

  private change(i: number, fn: (f: CallField) => CallField): void {
    const next = this.fields().map((f, k) => (k === i ? fn(f) : f));
    this.fields.set(next);
    const { json, problem } = argsOf(next, this.call().args);
    this.edit.emit({ json, edited: !sameArgs(json, this.call().args), problem });
  }
}
