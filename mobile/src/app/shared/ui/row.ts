import { booleanAttribute, ChangeDetectionStrategy, Component, input } from '@angular/core';
import { NPlus } from './plus';

/**
 * A row between hairlines: `[kind 40px]? name / sub-line [end]`.
 *
 * - `kind` is the cap column that replaces icons where kinds mix (`appr`, `run`, `mcp`, `skill`): a
 *   kind word, never a count (a count goes in the section head, `n-section-head [count]`).
 * - `action` makes an action row ("Add an MCP server by address"): the app's one `+` (`n-plus`, at
 *   the icon size) in the kind column, centred on the label, and the text in cap.
 * - `tree` draws a tree child: indented, 40px tall, with a Mono `├` (`mid`) or `└` (`last`) guide.
 * - The end slot (the default content) holds ONE thing: a state cell, a value (`<span nValue>`),
 *   one small key, a three-way switch or a toggle.
 * - `[below]` content goes under the sub-line (a track, a note in a colour of its own).
 *
 * No icon tiles. Make the whole row the target with `interactive` (role button, focusable, Enter and
 * Space click it) and bind `(click)`. A row that opens a page says so with `nav`: a quiet Mono `›`
 * after its end (and `nav` makes it interactive). A row that reads out a value, toggles in place or
 * opens a sheet has none.
 */
@Component({
  selector: 'n-row',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NPlus],
  template: `
    @if (tree()) {
      <span class="guide" aria-hidden="true">{{ tree() === 'last' ? '└' : '├' }}</span>
    }
    @if (action()) {
      <span class="kind"><n-plus /></span>
    } @else if (kind()) {
      <span class="kind">{{ kind() }}</span>
    }
    <div class="main">
      <div class="name" [class.mono]="mono()">{{ name() }}<ng-content select="[name]" /></div>
      @if (sub()) {
        <div class="sub" [class.wrap]="wrap()" [class.mono]="monoSub()">{{ sub() }}</div>
      }
      <ng-content select="[below]" />
    </div>
    <div class="end"><ng-content /></div>
    @if (nav()) {
      <span class="chev" aria-hidden="true">›</span>
    }
  `,
  styleUrl: './row.scss',
  host: {
    '[class.action]': 'action()',
    '[class.tree]': '!!tree()',
    '[class.interactive]': 'interactive() || nav()',
    '[class.nav]': 'nav()',
    '[attr.role]': "interactive() || nav() ? 'button' : null",
    '[attr.tabindex]': 'interactive() || nav() ? 0 : null',
    '(keydown.enter)': 'press($event)',
    '(keydown.space)': 'press($event)',
  },
})
export class NRow {
  readonly name = input<string>('');
  readonly sub = input<string>();
  readonly kind = input<string>();
  readonly mono = input(false, { transform: booleanAttribute });
  readonly monoSub = input(false, { transform: booleanAttribute });
  /** Let the sub-line wrap instead of ending in an ellipsis. */
  readonly wrap = input(false, { transform: booleanAttribute });
  readonly action = input(false, { transform: booleanAttribute });
  readonly tree = input<'mid' | 'last' | null>(null);
  readonly interactive = input(false, { transform: booleanAttribute });
  /** The row opens a page: it is interactive and ends in a `›`. */
  readonly nav = input(false, { transform: booleanAttribute });

  protected press(event: Event): void {
    if (!(this.interactive() || this.nav()) || event.target !== event.currentTarget) return;
    event.preventDefault();
    (event.currentTarget as HTMLElement).click();
  }
}
