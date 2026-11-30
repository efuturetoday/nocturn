import { booleanAttribute, ChangeDetectionStrategy, Component, input } from '@angular/core';

/** How much room a column leaves under its last line (`n-page-body [end]`). */
export type PageBodyEnd = 'page' | 'foot' | 'screen' | 'none';

/**
 * The content column of a page (a-spec "Page body"): what scrolls on every routed page, on each pane
 * of a pager, on the voice screen and on a full-screen sheet stands in one of these. It owns the
 * column's geometry and nothing else: the box stops at the reading measure (`--n-measure`, the
 * gutter inside it) and centres, the gutter on both sides, the room under the last line. So on a
 * phone the content runs gutter to gutter, and on a desktop or beside a pinned drawer every page's
 * content stands in the same centred column as the transcript, the composer and the sheets.
 *
 * - `measure="wide"` stops at `--n-measure-wide` instead: a table that reads across many columns
 *   (the permission matrix from md). Nothing else is wider.
 * - `end` is the room under the last line: `page` (the default, `space-8`), `foot` when a footer
 *   (an `ion-footer`: buttons, a legend) follows the scroll and spaces itself (`space-4`), `screen`
 *   when the column ends on the screen's bottom edge with nothing under it (Discover, pairing:
 *   `space-6` and the home indicator), `none` when what holds the column keeps the bottom itself (a
 *   conversation's content padding follows the composer; the composer; the voice screen's keys).
 * - `fill` makes the column at least as tall as what holds it, a flex column, so a page can push its
 *   last part to the bottom (a `flex: 1` spacer, or `justify-content: flex-end` on the start page).
 *
 * Top air is the first line's own (a section head brings its 24px), so the block adds none. A band
 * that runs to the column's edges (the start page's panel, the tree's sum line) does what a row
 * does: it reaches over the gutter with a negative margin and takes it back as padding. Inside a
 * sheet `n-sheet` is the column: the modal already stops at the measure (4-ionic-parts.css).
 *
 * Why an element and not a class: a shared class would be a utility class (none in this app) and a
 * mixin would leave every page declaring the geometry again, where it drifted before. As an element
 * the geometry is written once, here, and `scripts/one-page-body.mjs` (`npm run lint:styles`) can
 * refuse a page that declares the measure or a centred gutter column of its own, and one whose
 * template has no `n-page-body`.
 */
@Component({
  selector: 'n-page-body',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `<ng-content />`,
  styleUrl: './page-body.scss',
  host: {
    '[class.wide]': "measure() === 'wide'",
    '[class.fill]': 'fill()',
    '[class.end-foot]': "end() === 'foot'",
    '[class.end-screen]': "end() === 'screen'",
    '[class.end-none]': "end() === 'none'",
  },
})
export class NPageBody {
  readonly measure = input<'reading' | 'wide'>('reading');
  readonly end = input<PageBodyEnd>('page');
  readonly fill = input(false, { transform: booleanAttribute });
}
