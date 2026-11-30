import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { KINDS, type Kind } from './extensions.model';
import { KindGlyph } from './kind-glyph';

/**
 * What an extension is, said first: its mark and its kind in cap (`■ PLUGIN`, `■ MCP SERVER`), in ink,
 * so it reads at a glance beside the faint caps of what a card shows. The card's top line, the
 * product page's head and the Library's explanation all say a kind this way. `also` adds what rides
 * along (`PLUGIN + SKILL`).
 */
@Component({
  selector: 'app-kind-label',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [KindGlyph],
  template: `<app-kind-glyph [kind]="kind()" /><span class="word">{{ word() }}</span>`,
  styleUrl: './kind-label.scss',
})
export class KindLabel {
  readonly kind = input.required<Kind>();
  /** Another kind it carries with it: a plugin's skill. */
  readonly also = input<Kind>();

  protected readonly word = computed(() => {
    const also = this.also();
    return also ? `${KINDS[this.kind()].label} + ${KINDS[also].label}` : KINDS[this.kind()].label;
  });
}
