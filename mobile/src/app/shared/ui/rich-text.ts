import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  SecurityContext,
  ViewEncapsulation,
  afterRenderEffect,
  booleanAttribute,
  inject,
  input,
  output,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { DomSanitizer } from '@angular/platform-browser';
import { MarkdownComponent, renderOutgoing, sendableLink } from '../markdown';
import { markdownOf } from './rich-text-markdown';

type Command = 'bold' | 'italic' | 'insertUnorderedList' | 'insertOrderedList' | 'link' | 'quote';

/** The keys of the toolbar, in order. `text` is the key's face (Mono caps); `kbd` its shortcut. */
const KEYS: readonly { cmd: Command; text: string; label: string; kbd?: string }[] = [
  { cmd: 'bold', text: 'B', label: 'Bold', kbd: 'B' },
  { cmd: 'italic', text: 'I', label: 'Italic', kbd: 'I' },
  { cmd: 'insertUnorderedList', text: 'List', label: 'Bulleted list' },
  { cmd: 'insertOrderedList', text: '1.', label: 'Numbered list' },
  { cmd: 'link', text: 'Link', label: 'Link', kbd: 'K' },
  { cmd: 'quote', text: 'Quote', label: 'Quote' },
];

/** What a link's field may hold, made a destination: an address becomes mailto:, a bare host https://. */
export function linkTarget(typed: string): string {
  const t = typed.trim();
  if (/^[^\s@/:]+@[^\s@]+\.[^\s@]+$/.test(t)) return `mailto:${t}`;
  if (/^[\w-]+(\.[\w-]+)+([/?#]\S*)?$/.test(t)) return `https://${t}`;
  return t;
}

function escapeHtml(s: string): string {
  return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
}

/**
 * Rich text that is Markdown (`n-rich-text`): what a `format: markdown` property holds (a mail's
 * body), edited as it will be read, kept and handed on as Markdown. `value` in, `valueChange` out;
 * nothing but Markdown crosses either.
 *
 * Five things and no more: bold, italics, a bulleted and a numbered list, a link (to http(s) or
 * mailto, as the daemon sends one) and a quote, on a row of Mono cap keys over the text (a 44px
 * target each, lit while the caret stands in what it makes), and Cmd/Ctrl+B, I and K. PREVIEW at
 * the row's end shows the Markdown rendered as it is sent (`renderOutgoing`, the daemon's rules), and
 * `readonly` shows only that.
 *
 * Why not TipTap or another editor: ProseMirror, TipTap's core and a Markdown serializer come to
 * well over 100 kB minified for five marks, and each brings a document model to keep in step with
 * Markdown. This is a contenteditable loaded with the outgoing renderer's HTML (marked, already in
 * the app, sanitized by Angular), edited by the browser's own commands (`execCommand`: deprecated
 * but kept by every engine, and the one way that keeps the platform's undo, selection and iOS
 * keyboard behaviour), and written back by a small serializer (`rich-text-markdown.ts`): about
 * 11 kB minified (5 kB gzipped) of the app's own code, in the lazy chunk that draws a form, not in
 * the first bundle (which is why `index.ts` does not export it). Paste is plain text, so nothing a
 * clipboard holds reaches the text as markup; a drop is refused for the same reason.
 *
 * On a phone the keys keep the text's selection: they take no focus (`mousedown` prevented), and the
 * link's field keeps the range it was opened on and puts it back before the link is made.
 */
@Component({
  selector: 'n-rich-text',
  changeDetection: ChangeDetectionStrategy.OnPush,
  // The text's elements arrive through innerHTML and the browser's commands, so they carry no
  // _ngcontent attribute: every rule is scoped under n-rich-text by hand.
  encapsulation: ViewEncapsulation.None,
  imports: [MarkdownComponent],
  template: `
    @if (readonly()) {
      <app-markdown class="shown" outgoing [text]="value()" />
    } @else {
      <div class="bar" role="toolbar" [attr.aria-label]="'Format ' + label()" (mousedown)="keep($event)">
        @if (!preview()) {
          @for (k of keys; track k.cmd) {
            <button
            type="button"
            class="k"
            [class]="k.cmd"
            [attr.aria-label]="k.label"
            [attr.title]="k.kbd ? k.label + ' (' + mod + k.kbd + ')' : k.label"
            [attr.aria-pressed]="!!lit()[k.cmd]"
            (click)="apply(k.cmd)"
          >
            {{ k.text }}
          </button>
          }
        }
        <!-- In the preview nothing can be formatted, so its keys go and this one leads back. -->
        <button
          type="button"
          class="k end"
          [attr.aria-pressed]="preview()"
          (click)="preview.set(!preview()); linking.set(null)"
        >
          {{ preview() ? 'Edit' : 'Preview' }}
        </button>
      </div>
      @if (linking(); as l) {
        <div class="linkrow">
          <input
            #url
            type="url"
            inputmode="url"
            autocapitalize="off"
            autocomplete="off"
            spellcheck="false"
            placeholder="https://… or name@example.com"
            aria-label="Link to"
            [value]="l.href"
            (keydown.enter)="$event.preventDefault(); setLink(url.value)"
            (keydown.escape)="closeLink()"
          />
          <button type="button" class="k" (mousedown)="keep($event)" (click)="setLink(url.value)">Set</button>
          @if (l.existing) {
            <button type="button" class="k" (mousedown)="keep($event)" (click)="unlink()">Unlink</button>
          }
          <button type="button" class="k" (mousedown)="keep($event)" (click)="closeLink()">Cancel</button>
        </div>
        @if (l.problem) {
          <p class="why" role="alert">{{ l.problem }}</p>
        }
      }
      <div
        #area
        class="area"
        contenteditable="true"
        role="textbox"
        aria-multiline="true"
        spellcheck="true"
        [attr.aria-label]="label()"
        [attr.data-placeholder]="placeholder()"
        [class.empty]="empty()"
        [hidden]="preview()"
        (input)="changed()"
        (keydown)="key($event)"
        (keyup)="light()"
        (mouseup)="light()"
        (focus)="focused()"
        (paste)="paste($event)"
        (drop)="$event.preventDefault()"
      ></div>
      @if (preview()) {
        <app-markdown class="shown" outgoing [text]="current()" />
      }
    }
  `,
  styleUrl: './rich-text.scss',
  host: { '[class.off]': 'readonly()' },
})
export class NRichText {
  /** The Markdown. */
  readonly value = input('');
  readonly label = input('Text');
  readonly placeholder = input('');
  /** Shown as it is sent, not edited. */
  readonly readonly = input(false, { transform: booleanAttribute });
  /** The Markdown after every change. */
  readonly valueChange = output<string>();

  protected readonly keys = KEYS;
  protected readonly mod = /Mac|iPhone|iPad/.test(globalThis.navigator?.platform ?? '') ? '⌘' : 'Ctrl+';
  protected readonly preview = signal(false);
  protected readonly empty = signal(true);
  /** The commands the caret stands in. */
  protected readonly lit = signal<Partial<Record<Command, boolean>>>({});
  /** The link field, while it is open: what it holds, whether it edits a link, what is wrong. */
  protected readonly linking = signal<{ href: string; existing: boolean; problem?: string } | null>(null);

  private readonly area = viewChild<ElementRef<HTMLElement>>('area');
  private readonly urlField = viewChild<ElementRef<HTMLInputElement>>('url');
  private readonly sanitizer = inject(DomSanitizer);
  /** The Markdown the text holds now: what was loaded, or written since. */
  protected readonly current = signal('');
  /** The element the current Markdown was loaded into: a new one (after readonly) is loaded again. */
  private loadedInto: HTMLElement | null = null;
  /** The selection inside the text, kept for the link field, which takes the focus. */
  private range: Range | null = null;

  constructor() {
    // A value that is not what this editor last wrote (another draft, the daemon's answer) is loaded;
    // its own echo is not, so the caret stays where it is while the owner types.
    afterRenderEffect({
      write: () => {
        const v = this.value();
        const el = this.area()?.nativeElement ?? null;
        untracked(() => {
          if (!el || (el === this.loadedInto && v === this.current())) return;
          this.load(el, v);
        });
      },
    });
    afterRenderEffect(() => {
      if (this.linking()) this.urlField()?.nativeElement.focus();
    });
  }

  private load(el: HTMLElement, md: string): void {
    el.innerHTML = this.sanitizer.sanitize(SecurityContext.HTML, renderOutgoing(md)) ?? '';
    this.loadedInto = el;
    this.current.set(markdownOf(el));
    this.empty.set(!this.current());
  }

  /** A toolbar key takes no focus, so the text keeps its selection (and a phone its keyboard). */
  protected keep(e: Event): void {
    e.preventDefault();
  }

  protected focused(): void {
    // Enter makes a paragraph, not a <div>, where the engine has the choice.
    exec('defaultParagraphSeparator', 'p');
    exec('styleWithCSS', 'false');
  }

  protected changed(): void {
    const el = this.area()?.nativeElement;
    if (!el) return;
    const md = markdownOf(el);
    this.current.set(md);
    this.empty.set(!md);
    this.valueChange.emit(md);
    this.light();
  }

  protected key(e: KeyboardEvent): void {
    if (!(e.metaKey || e.ctrlKey) || e.altKey) return;
    const cmd = ({ b: 'bold', i: 'italic', k: 'link' } as const)[e.key.toLowerCase() as 'b' | 'i' | 'k'];
    if (!cmd || e.shiftKey) return;
    e.preventDefault();
    this.apply(cmd);
  }

  /** Paste is plain text: a clipboard's markup never reaches the Markdown. */
  protected paste(e: ClipboardEvent): void {
    e.preventDefault();
    const text = e.clipboardData?.getData('text/plain') ?? '';
    if (text) exec('insertText', text);
    this.changed();
  }

  protected apply(cmd: Command): void {
    const el = this.area()?.nativeElement;
    if (!el || this.preview()) return;
    if (!this.inside(el)) {
      el.focus();
      placeAtEnd(el);
    }
    switch (cmd) {
      case 'link':
        this.openLink(el);
        return;
      case 'quote': {
        const quote = closest(el, 'BLOCKQUOTE');
        if (quote) unwrap(quote);
        else exec('formatBlock', 'blockquote');
        break;
      }
      default:
        exec(cmd);
    }
    this.changed();
  }

  private openLink(el: HTMLElement): void {
    const sel = document.getSelection();
    this.range = sel?.rangeCount ? sel.getRangeAt(0).cloneRange() : null;
    const a = closest(el, 'A');
    const picked = sel?.toString().trim() ?? '';
    const href = a?.getAttribute('href') ?? (sendableLink(linkTarget(picked)) && !/\s/.test(picked) ? picked : '');
    this.linking.set({ href, existing: !!a });
  }

  protected setLink(typed: string): void {
    const href = linkTarget(typed);
    if (!href) {
      this.closeLink();
      return;
    }
    if (!sendableLink(href)) {
      this.linking.update(
        (l) => l && { ...l, href: typed, problem: 'A link goes to a web page (https://) or an address.' },
      );
      return;
    }
    const el = this.restore();
    if (!el) return;
    const a = closest(el, 'A');
    const sel = document.getSelection();
    if (a) a.setAttribute('href', href);
    else if (!sel || sel.isCollapsed) {
      const words = href.replace(/^mailto:/i, '');
      exec('insertHTML', `<a href="${escapeHtml(href)}">${escapeHtml(words)}</a>`);
    } else exec('createLink', href);
    this.linking.set(null);
    this.changed();
  }

  protected unlink(): void {
    const el = this.restore();
    if (!el) return;
    const a = closest(el, 'A');
    if (a) {
      const r = document.createRange();
      r.selectNodeContents(a);
      document.getSelection()?.removeAllRanges();
      document.getSelection()?.addRange(r);
      exec('unlink');
    }
    this.linking.set(null);
    this.changed();
  }

  protected closeLink(): void {
    this.linking.set(null);
    this.restore();
  }

  /** Puts the text's focus and its kept selection back; the text, or null where it is gone. */
  private restore(): HTMLElement | null {
    const el = this.area()?.nativeElement;
    if (!el) return null;
    el.focus();
    if (this.range && el.contains(this.range.commonAncestorContainer)) {
      const sel = document.getSelection();
      sel?.removeAllRanges();
      sel?.addRange(this.range);
    }
    return el;
  }

  /** Lights the keys of what the caret stands in. */
  protected light(): void {
    const el = this.area()?.nativeElement;
    if (!el || !this.inside(el)) return;
    this.lit.set({
      bold: state('bold'),
      italic: state('italic'),
      insertUnorderedList: !!closest(el, 'UL'),
      insertOrderedList: !!closest(el, 'OL'),
      link: !!closest(el, 'A'),
      quote: !!closest(el, 'BLOCKQUOTE'),
    });
  }

  private inside(el: HTMLElement): boolean {
    const n = document.getSelection()?.anchorNode;
    return !!n && el.contains(n);
  }
}

/** An editing command; false where the engine has none (a test's DOM). */
function exec(cmd: string, value?: string): boolean {
  try {
    return document.execCommand(cmd, false, value);
  } catch {
    return false;
  }
}

function state(cmd: string): boolean {
  try {
    return document.queryCommandState(cmd);
  } catch {
    return false;
  }
}

/** The nearest element of a tag around the selection, inside the text. */
function closest(root: HTMLElement, tag: string): HTMLElement | null {
  let n: Node | null | undefined = document.getSelection()?.anchorNode;
  while (n && n !== root) {
    if (n.nodeName === tag) return n as HTMLElement;
    n = n.parentNode;
  }
  return null;
}

/** Takes a quote away and leaves what it held, a line of loose words made a paragraph. */
function unwrap(quote: HTMLElement): void {
  const parent = quote.parentNode;
  if (!parent) return;
  let p: HTMLElement | null = null;
  for (const n of Array.from(quote.childNodes)) {
    const inline = n.nodeType === Node.TEXT_NODE || !/^(P|DIV|UL|OL|BLOCKQUOTE|PRE|H\d|TABLE|HR)$/.test(n.nodeName);
    if (inline) {
      p ??= parent.insertBefore(document.createElement('p'), quote);
      p.appendChild(n);
    } else {
      p = null;
      parent.insertBefore(n, quote);
    }
  }
  quote.remove();
}

function placeAtEnd(el: HTMLElement): void {
  const r = document.createRange();
  r.selectNodeContents(el);
  r.collapse(false);
  const sel = document.getSelection();
  sel?.removeAllRanges();
  sel?.addRange(r);
}
