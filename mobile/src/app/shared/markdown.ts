import {
  Component,
  ChangeDetectionStrategy,
  ViewEncapsulation,
  booleanAttribute,
  input,
  computed,
} from '@angular/core';
import { Marked, marked } from 'marked';

/**
 * Markdown config. `image` is neutered to a link (never an <img>) so chat content can't trigger
 * an egress fetch from the device — the exfil vector Nocturn defends against. Raw HTML in the
 * model output is NOT injected: Angular's built-in sanitizer strips scripts / on*-handlers /
 * javascript: URLs when the result is bound via [innerHTML].
 *
 * `breaks: false`: a single newline is a space, as Markdown means it. Models wrap long paragraphs
 * at a fixed column, and with breaks on every one of those wraps became a line break in the middle
 * of a sentence. A paragraph ends at a blank line; a hard break is two trailing spaces.
 */
marked.use({
  gfm: true,
  breaks: false,
  renderer: {
    image(token) {
      return `<a href="${token.href}" class="md-img">🖼 ${escapeHtml(token.text || 'image')}</a>`;
    },
  },
});

/** Minimal HTML escape for text we splice into renderer output. */
function escapeHtml(s: string): string {
  return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
}

function odd(count: number): boolean {
  return count % 2 === 1;
}
function occurrences(s: string, sub: string): number {
  return s.split(sub).length - 1;
}

/**
 * Auto-close dangling inline markers so emphasis/code formats WHILE streaming — before the real
 * closing marker arrives. Incomplete block constructs (tables) are left alone: marked defers them
 * until complete on its own. Heuristic; worst case a marker formats a beat late, never corrupts.
 */
export function completeStreaming(src: string): string {
  let s = src;

  // Open fenced code block → close it (renders as a live code block); its body is literal, so
  // do NOT touch inline markers inside it.
  if (odd(occurrences(s, '```'))) return s + '\n```';

  // Inline code span.
  if (odd((s.match(/`/g) || []).length)) s += '`';

  // Strong before emphasis to avoid mis-nesting.
  if (odd(occurrences(s, '**'))) s += '**';
  const stars = s.replace(/\*\*/g, '').match(/\*/g); // single * (excluding ** pairs)
  if (stars && odd(stars.length)) s += '*';

  if (odd(occurrences(s, '__'))) s += '__';
  const unders = s.replace(/__/g, '').match(/_/g);
  if (unders && odd(unders.length)) s += '_';

  if (odd(occurrences(s, '~~'))) s += '~~';

  return s;
}

/** Render markdown → HTML string (streaming-safe). Bind via [innerHTML] so Angular sanitizes. */
export function renderMarkdown(src: string): string {
  const html = marked.parse(completeStreaming(src), { async: false }) as string;
  return (
    html
      // Open links out-of-app, never as a same-origin/prefetched navigation.
      .replace(/<a href/g, '<a target="_blank" rel="noopener noreferrer" href')
      // Wrap tables in a horizontal scroller — a wide table scrolls inside its own box instead of
      // squishing every column to per-character wrapping (or forcing the whole page wide).
      .replace(/<table>/g, '<div class="table-wrap"><table>')
      .replace(/<\/table>/g, '</table></div>')
  );
}

/** Whether a link may be one in what nocturn sends: the web and an address (internal/mail's rule). */
export function sendableLink(href: string): boolean {
  return /^(https?:\/\/|mailto:)/i.test(href.trim());
}

/** A destination as an attribute: percent-encoded as marked does it, then escaped. */
function hrefOf(href: string): string {
  let url = href.trim();
  try {
    url = encodeURI(url).replace(/%25/g, '%');
  } catch {
    // A lone surrogate: keep it as written; the escape below still holds.
  }
  return escapeHtml(url);
}

/**
 * The Markdown nocturn sends as rich text (a mail's body, `format: markdown`), rendered by the rules
 * the daemon renders its HTML part by (internal/mail/render.go, goldmark), so a preview shows what
 * arrives: GitHub's Markdown without task boxes, a line break kept as one, raw HTML shown as the text
 * it is, a link only to http(s) or mailto (any other keeps its words), a picture as a link to it.
 * Two renderers of one Markdown can still differ at the edges (how an odd emphasis run nests, a
 * table cell's alignment); the five things the editor writes render alike.
 */
let outgoing: Marked | undefined;

/** The outgoing renderer, made on first use: nothing is configured where nothing is sent. */
function outgoingMarked(): Marked {
  return (outgoing ??= new Marked({
    gfm: true,
    breaks: true,
    renderer: {
      html({ text, block }) {
        if (!block) return escapeHtml(text);
        return `<p>${escapeHtml(text.replace(/\s+$/, '')).replace(/\n/g, '<br>\n')}</p>\n`;
      },
      link({ href, tokens }) {
        const words = this.parser.parseInline(tokens);
        return sendableLink(href) ? `<a href="${hrefOf(href)}">${words}</a>` : words;
      },
      image({ href, text }) {
        const words = escapeHtml(text || href);
        return sendableLink(href) ? `<a href="${hrefOf(href)}">${words}</a>` : escapeHtml(text);
      },
      checkbox({ checked }) {
        return checked ? '[x] ' : '[ ] ';
      },
    },
  }));
}

/** Render Markdown as nocturn sends it (above). Bind via [innerHTML], which sanitizes once more. */
export function renderOutgoing(src: string): string {
  return outgoingMarked().parse(src, { async: false });
}

/** Renders a (possibly still-streaming) markdown string. Used for assistant chat content; with
    `outgoing`, Markdown as nocturn sends it (`renderOutgoing`: a mail's body as it arrives). */
@Component({
  selector: 'app-markdown',
  changeDetection: ChangeDetectionStrategy.OnPush,
  // None: the rendered markdown is injected via [innerHTML], so those nodes never receive the
  // component's _ngcontent attribute — Emulated encapsulation would leave every rule unmatched
  // (the whole stylesheet dead). So these styles are GLOBAL; the container class must therefore be
  // app-unique. `.md` is NOT unique — it is Ionic's platform MODE class, stamped on every ion-*
  // component (ion-tab-bar.md, ion-tab-button.md, …). A global `.md { display: block }` overrode
  // Ionic's `:host { display: flex }` and broke the tab bar (buttons stacked vertically). Hence
  // `.markdown`, which nothing else uses.
  encapsulation: ViewEncapsulation.None,
  template: `<div class="markdown" [innerHTML]="html()"></div>`,
  styleUrl: './markdown.scss',
})
export class MarkdownComponent {
  readonly text = input.required<string>();
  readonly outgoing = input(false, { transform: booleanAttribute });
  protected readonly html = computed(() =>
    this.outgoing() ? renderOutgoing(this.text()) : renderMarkdown(this.text()),
  );
}
