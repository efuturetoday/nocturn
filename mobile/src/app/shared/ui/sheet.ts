import {
  booleanAttribute,
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  Directive,
  inject,
  input,
  output,
  signal,
  TemplateRef,
  ViewContainerRef,
} from '@angular/core';
import { NgTemplateOutlet } from '@angular/common';
import type { ModalOptions } from '@ionic/angular/standalone';
import { NId } from './id';
import { NLed } from './led';
import type { Signal } from './types';

/**
 * The sheet conventions. Every form and every choice is a sheet: an `ion-modal` with a `surface`
 * background, a 1px `rule-strong` top edge, 4px top corners and no grabber (4-ionic-parts.css).
 * A sheet is as tall as its content, anchored to the bottom, at most 90% of the screen, and its body
 * scrolls past that; a swipe down closes it. `full` is for a sheet that needs the whole screen (a
 * page with an ion-content of its own). `ion-alert` is only for a yes/no confirmation (`confirm`).
 *
 * Open one with these options, inline (`<ion-modal [isOpen] ...>` spread by hand) or through
 * ModalController: `modals.create({ ...sheetOptions(), component })`.
 */
export function sheetOptions(opts: { full?: boolean } = {}): Partial<ModalOptions> {
  const css = ['n-sheet'];
  if (opts.full) css.push('n-sheet-full');
  return {
    handle: false,
    breakpoints: opts.full ? undefined : [0, 1],
    initialBreakpoint: opts.full ? undefined : 1,
    cssClass: css,
  };
}

/**
 * The layout inside a sheet, one structure for every sheet (a-spec "Sheet"): a head that stays, the
 * content that scrolls under it, and an optional foot that stays at the bottom.
 *
 * - The head: the title in the title style with one quiet dismiss at its right, an underlined word in
 *   `sub` (`Close`; `Later` on a question that keeps waiting). Under the title an optional `cap` line
 *   of context (`label`, a `led` before it, an identifier after it as `ident`: `EDIT · weather`). A
 *   sheet that lays out its own head (the approval sheet: the question with its queue) gives neither
 *   `heading` nor `dismissLabel`, projects its head as `[head]` content, and `name` says what it is
 *   called for a screen reader.
 * - The content (a fact table, a selector, a form) is padded by the gutter and scrolls by itself once
 *   the sheet reaches its height (90% of the screen); the head and the foot stay where they are.
 * - The foot: the sheet's primary key where it ends a long form (`Add Vaultwarden`, `Make item`),
 *   kept in view under the content, on the bottom inset. Projected as `[foot]` content (`<div foot>`)
 *   by the template that holds the sheet, or, from a form component inside the sheet, as
 *   `<ng-template nSheetFoot>` (`NSheetFoot`), which the same form outside a sheet shows in place.
 *
 * The sheet is as tall as what it shows, up to that height, and stands on the bottom inset: the home
 * indicator, or the keyboard while it is up (`--n-bottom-inset`), so a focused field and the foot stay
 * above the keys. A sheet never has a second key that closes it (`Done`, `Cancel`).
 */
@Component({
  selector: 'n-sheet',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NLed, NId, NgTemplateOutlet],
  template: `
    <div class="head">
      @if (heading() || dismissLabel()) {
        <div class="top">
          <h2 class="title">{{ heading() }}</h2>
          @if (dismissLabel()) {
            <button type="button" class="later" (click)="dismiss.emit()">{{ dismissLabel() }}</button>
          }
        </div>
      }
      @if (label() || ident()) {
        <div class="context">
          @if (led(); as l) {
            <n-led [state]="l" />
          }
          <span class="label"
            >{{ label() }}
            @if (ident()) {
              @if (label()) {<span aria-hidden="true"> · </span>}<n-id>{{ ident() }}</n-id>
            }
          </span>
        </div>
      }
      <ng-content select="[head]" />
    </div>
    <div class="body"><ng-content /></div>
    <div class="foot">
      <ng-content select="[foot]" />
      @if (footTemplate(); as t) {
        <ng-container [ngTemplateOutlet]="t" />
      }
    </div>
  `,
  styleUrl: './sheet.scss',
  host: { role: 'dialog', '[attr.aria-label]': 'name() || heading() || label()' },
})
export class NSheet {
  /** The context line under the title, in cap. */
  readonly label = input<string>('');
  /** An identifier after the context (a widget, a holder), as written. */
  readonly ident = input<string>();
  /** An LED before the context, when it says a state (a question waiting). */
  readonly led = input<Signal>();
  /** What a screen reader calls the sheet; its heading or label when not given. */
  readonly name = input<string>();
  readonly heading = input<string>();
  /** The one quiet dismiss: `Close`, or `Later` for a question that keeps waiting. */
  readonly dismissLabel = input<string>();
  readonly dismiss = output<void>();

  /** The foot a form inside the sheet gives through `nSheetFoot`. */
  protected readonly footTemplate = signal<TemplateRef<unknown> | null>(null);

  /** Show `template` in the foot, or nothing (`null`); `NSheetFoot` calls it. */
  placeFoot(template: TemplateRef<unknown> | null): void {
    this.footTemplate.set(template);
  }
}

/**
 * A sheet's foot given from inside: a form component that may stand in a sheet writes its primary key
 * as `<ng-template nSheetFoot>…</ng-template>`. In a sheet the key goes to the sheet's foot, which
 * stays in view while the form scrolls; anywhere else (the same form on a page) it stands in place.
 */
@Directive({ selector: 'ng-template[nSheetFoot]' })
export class NSheetFoot {
  constructor() {
    const template = inject(TemplateRef);
    const sheet = inject(NSheet, { optional: true });
    if (!sheet) {
      inject(ViewContainerRef).createEmbeddedView(template);
      return;
    }
    sheet.placeFoot(template);
    inject(DestroyRef).onDestroy(() => sheet.placeFoot(null));
  }
}

/**
 * Where a long identifier may break: after a `/`, `?`, `&`, `#` or `=` of a URL or a path (never inside
 * `://`), and in one without a slash after a `.`, `-`, `_`, `:` or `@`; never between two letters.
 * The parts, joined, are the text.
 */
export function breakParts(text: string): string[] {
  const at = text.includes('/') ? '/?&#=' : '.-_:@';
  const parts: string[] = [];
  let start = 0;
  for (let i = 0; i < text.length - 1; i++) {
    // After the last of a run of separators, and never after a scheme's `://`.
    if (!at.includes(text[i]) || at.includes(text[i + 1]) || text.startsWith('://', i - 2)) continue;
    parts.push(text.slice(start, i + 1));
    start = i + 1;
  }
  parts.push(text.slice(start));
  return parts.filter((p) => p !== '');
}

/**
 * The fact table of a sheet: a 78px cap label column, Mono values, hairlines between, and a `note`
 * in the sub style under the value. `prose` sets the value in Sans (a sentence rather than an
 * identifier). Put the facts in a row directly in the sheet; the first draws the top hairline.
 *
 * `wide` widens the label column for labels a declaration chose rather than the page.
 *
 * An identifier (an address, a host, a path, an id) is given as `value` rather than as content: it
 * then breaks where its parts meet (`breakParts`: after a URL's `/`, a host's `.`), never in the
 * middle of a word, unless one part alone is wider than the column.
 */
@Component({
  selector: 'n-fact',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <span class="label">{{ label() }}</span>
    <div class="value" [class.prose]="prose()">
      @if (value(); as v) {
        <span class="id"
          >@for (part of parts(); track $index) {{{ part }}<wbr />}</span
        >
      }
      <ng-content />
      @if (note()) {
        <small>{{ note() }}</small>
      }
    </div>
  `,
  styleUrl: './fact.scss',
  host: { '[class.wide]': 'wide()' },
})
export class NFact {
  readonly label = input.required<string>();
  /** A wider label column (112px), for a table whose labels are words a declaration chose
      (`COLLECTION`, `ORGANISATION`); every fact of the table takes it, so the values line up. */
  readonly wide = input(false, { transform: booleanAttribute });
  readonly note = input<string>();
  readonly prose = input(false, { transform: booleanAttribute });
  /** An identifier to show, broken only where its parts meet. */
  readonly value = input<string>();
  protected readonly parts = computed(() => breakParts(this.value() ?? ''));
}
