import { booleanAttribute, ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import type { LibraryEntry } from '../../core/protocol/nocturn-protocol';
import { BlockComponent } from '../../shared/blocks/block';
import { NLed } from '../../shared/ui';
import { KINDS } from './extensions.model';
import { KindLabel } from './kind-label';
import { bringsWords, kindOf, pitchOf, previewsOf } from './library.model';

/**
 * One entry of the Library as a card on a shelf: square, a hairline outline, no shadow, as a work
 * item's card. Its top line says what it is, first and plainly (`■ SKILL`, `■ PLUGIN`, `■ MCP SERVER`,
 * `app-kind-label`). Under it what it shows: a plugin's first widget
 * drawn from its template's demo data by the renderer Home draws it with (`app-block` compact, inert,
 * no menu), or else an example of what to ask it. Then its title, one sentence of what it does for
 * you, and a cap foot: what it brings beside what it is (`2 WIDGETS · 1 TOOL`, `INSTRUCTIONS ONLY`,
 * `3 TOOLS · INSTRUCTIONS`), whether it is signed, and an LED once it is installed. The whole card opens its product page.
 */
@Component({
  selector: 'app-library-card',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [BlockComponent, KindLabel, NLed],
  template: `
    <button type="button" class="card" [attr.aria-label]="label()" (click)="open.emit()">
      <span class="top">
        <app-kind-label [kind]="kind()" />
      </span>
      <span class="show" inert>
        @if (preview(); as p) {
          <app-block chrome="compact" preview [block]="p.block" [size]="p.size" />
        } @else if (entry().example; as ask) {
          <span class="ask">Ask</span>
          <span class="example">{{ ask }}</span>
        }
      </span>
      <span class="title">{{ entry().title }}</span>
      @if (featured() && entry().publisher; as by) {
        <span class="by">{{ by }}</span>
      }
      <span class="pitch">{{ pitch() }}</span>
      <span class="foot">
        <span class="brings">{{ brings() }}</span>
        <span class="line">
          <span class="signed">{{ entry().signed ? 'Signed' : 'Not signed' }}</span>
          @if (installed()) {
            <span class="have"><n-led state="allow" />Installed</span>
          }
        </span>
      </span>
    </button>
  `,
  styleUrl: './library-card.scss',
  host: { '[class.featured]': 'featured()' },
})
export class LibraryCard {
  readonly entry = input.required<LibraryEntry>();
  /** It is installed in the workspace: an LED says so. */
  readonly installed = input(false, { transform: booleanAttribute });
  /** On the Featured shelf: wider, its publisher named. */
  readonly featured = input(false, { transform: booleanAttribute });
  readonly open = output<void>();

  protected readonly preview = computed(() => previewsOf(this.entry())[0] ?? null);
  protected readonly pitch = computed(() => pitchOf(this.entry()));
  protected readonly kind = computed(() => kindOf(this.entry()));
  protected readonly brings = computed(() => bringsWords(this.entry()));
  protected readonly label = computed(
    () =>
      `${KINDS[this.kind()].label}: ${this.entry().title}. ${this.pitch()} ${this.brings()}${this.installed() ? ', installed' : ''}`,
  );
}
