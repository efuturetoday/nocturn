import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import type { Kind } from './extensions.model';

/**
 * The small mark before a kind's cap word (`■ PLUGIN`), so the three read apart at a glance: a picture,
 * never a target, drawn in hairlines in the word's own ink at the cap's height, square as everything
 * is. A skill is a page of lines (instructions to read), a plugin a box with its code inside (it runs
 * in the sandbox), an MCP server two boxes joined by a line (a service Nocturn connects to).
 */
@Component({
  selector: 'app-kind-glyph',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <svg viewBox="0 0 10 10" aria-hidden="true">
      @switch (kind()) {
        @case ('skill') {
          <rect x="0.5" y="0.5" width="9" height="9" />
          <path d="M2.5 3.5h5M2.5 5.5h5M2.5 7.5h3" />
        }
        @case ('plugin') {
          <rect x="0.5" y="0.5" width="9" height="9" />
          <rect class="solid" x="3" y="3" width="4" height="4" />
        }
        @case ('mcp') {
          <rect class="solid" x="0" y="0" width="5" height="5" />
          <path d="M2.5 5v2.5h3" />
          <rect x="5.5" y="5.5" width="4" height="4" />
        }
      }
    </svg>
  `,
  styleUrl: './kind-glyph.scss',
})
export class KindGlyph {
  readonly kind = input.required<Kind>();
}
