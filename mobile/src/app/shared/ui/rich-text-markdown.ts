/**
 * The rich text editor's way back to Markdown: what a contenteditable holds (the HTML the editor was
 * loaded with, `renderOutgoing`, and what the browser's editing commands made of it) written out as
 * the Markdown it means. Bold `**`, italics `*`, bulleted `-` and numbered `1.` lists, links
 * `[words](url)`, quotes `>`, and a line break as a line break (the outgoing renderer keeps one);
 * headings, code, a rule, strikethrough and tables a loaded body may carry are kept as they came.
 * Everything else (a span, a font, an underline) gives its words and nothing more, and a link to
 * anything but http(s) or mailto keeps its words only, as the daemon renders it.
 *
 * Text is escaped only where Markdown would read it as markup (`escapeText`), and where a line would
 * start a heading, a quote or a list. Raw HTML is not escaped: both renderers show it as the text it
 * is.
 */

const BLOCKS = new Set([
  'P',
  'DIV',
  'H1',
  'H2',
  'H3',
  'H4',
  'H5',
  'H6',
  'UL',
  'OL',
  'LI',
  'BLOCKQUOTE',
  'PRE',
  'HR',
  'TABLE',
]);

const isBlock = (n: Node): n is HTMLElement => n.nodeType === Node.ELEMENT_NODE && BLOCKS.has(n.nodeName);

/** The Markdown a rich text root (or any element) holds. */
export function markdownOf(root: Node): string {
  return blocksOf(root)
    .join('\n\n')
    .replace(/\n{3,}/g, '\n\n')
    .trim();
}

/** The blocks under a node: its block children, and each run of inline ones between as a paragraph. */
function blocksOf(parent: Node): string[] {
  const out: string[] = [];
  let run: Node[] = [];
  const flush = () => {
    const text = lineStarts(tidy(inlineOf(run)));
    if (text) out.push(text);
    run = [];
  };
  for (const n of Array.from(parent.childNodes)) {
    if (isBlock(n)) {
      flush();
      const b = blockOf(n);
      if (b) out.push(b);
    } else {
      run.push(n);
    }
  }
  flush();
  return out;
}

function blockOf(el: HTMLElement): string {
  switch (el.nodeName) {
    case 'P':
    case 'DIV':
    case 'LI':
      return blocksOf(el).join('\n\n');
    case 'H1':
    case 'H2':
    case 'H3':
    case 'H4':
    case 'H5':
    case 'H6': {
      const text = tidy(inlineOf(Array.from(el.childNodes))).replace(/\n/g, ' ');
      return text ? `${'#'.repeat(Number(el.nodeName[1]))} ${text}` : '';
    }
    case 'BLOCKQUOTE': {
      const inner = blocksOf(el).join('\n\n');
      return inner
        ? inner
            .split('\n')
            .map((l) => (l ? `> ${l}` : '>'))
            .join('\n')
        : '';
    }
    case 'UL':
    case 'OL':
      return listOf(el);
    case 'PRE': {
      const code = (el.textContent ?? '').replace(/\n$/, '');
      const fence = '`'.repeat(Math.max(3, longestRun(code, '`') + 1));
      return `${fence}\n${code}\n${fence}`;
    }
    case 'HR':
      return '---';
    case 'TABLE':
      return tableOf(el);
  }
  return '';
}

/** A list, tight: one item a line, an item's further lines and nested lists under its words. */
function listOf(list: HTMLElement): string {
  const ordered = list.nodeName === 'OL';
  let n = Number(list.getAttribute('start') ?? '1');
  if (!Number.isFinite(n) || n < 0) n = 1;
  const items: string[] = [];
  for (const child of Array.from(list.childNodes)) {
    let text: string;
    if (child.nodeName === 'LI') text = blocksOf(child).join('\n');
    else if (isBlock(child)) text = blockOf(child);
    else text = lineStarts(tidy(inlineOf([child])));
    if (!text) continue;
    const marker = ordered ? `${n++}. ` : '- ';
    const pad = ' '.repeat(marker.length);
    items.push(
      marker +
        text
          .split('\n')
          .map((l, i) => (i === 0 || !l ? l : pad + l))
          .join('\n'),
    );
  }
  return items.join('\n');
}

function tableOf(table: HTMLElement): string {
  const rows = Array.from(table.querySelectorAll('tr')).map((tr) =>
    Array.from(tr.children).map((cell) =>
      tidy(inlineOf(Array.from(cell.childNodes)))
        .replace(/\n/g, ' ')
        .replace(/\|/g, '\\|'),
    ),
  );
  if (!rows.length) return '';
  const width = Math.max(...rows.map((r) => r.length));
  const line = (r: string[]) => `| ${Array.from({ length: width }, (_, i) => r[i] ?? '').join(' | ')} |`;
  return [line(rows[0]), line(Array(width).fill('---')), ...rows.slice(1).map(line)].join('\n');
}

/** The Markdown of a run of inline nodes. */
function inlineOf(nodes: Node[]): string {
  return nodes.map(inlineNode).join('');
}

function inlineNode(n: Node): string {
  if (n.nodeType === Node.TEXT_NODE) return escapeText((n.textContent ?? '').replace(/[ \t\r\n]+/g, ' '));
  if (n.nodeType !== Node.ELEMENT_NODE) return '';
  const el = n as HTMLElement;
  const inner = () => inlineOf(Array.from(el.childNodes));
  switch (el.nodeName) {
    case 'BR':
      return '\n';
    case 'B':
    case 'STRONG':
      return wrap(inner(), '**');
    case 'I':
    case 'EM':
      return wrap(inner(), '*');
    case 'DEL':
    case 'S':
    case 'STRIKE':
      return wrap(inner(), '~~');
    case 'CODE': {
      const code = el.textContent ?? '';
      if (!code) return '';
      const ticks = '`'.repeat(longestRun(code, '`') + 1);
      const pad = code.startsWith('`') || code.endsWith('`') ? ' ' : '';
      return `${ticks}${pad}${code}${pad}${ticks}`;
    }
    case 'A':
      return linkOf(el, inner());
    case 'IMG':
      return escapeText(el.getAttribute('alt') ?? '');
    case 'SPAN': {
      // What an editing command leaves styled instead of tagged (Chrome merging two lines).
      let text = inner();
      const weight = el.style.fontWeight;
      if (weight === 'bold' || Number(weight) >= 600) text = wrap(text, '**');
      if (el.style.fontStyle === 'italic') text = wrap(text, '*');
      return text;
    }
  }
  return isBlock(el) ? blockOf(el) : inner();
}

/** Emphasis around words, its markers inside the spaces at either end (`** x **` is no emphasis). */
function wrap(text: string, marker: string): string {
  const m = /^(\s*)([\s\S]*?)(\s*)$/.exec(text);
  if (!m || !m[2]) return text;
  return `${m[1]}${marker}${m[2]}${marker}${m[3]}`;
}

function linkOf(a: HTMLElement, words: string): string {
  const href = (a.getAttribute('href') ?? '').trim();
  if (!/^(https?:\/\/|mailto:)/i.test(href)) return words;
  if (!words.trim()) return '';
  // A bare address or URL reads best as itself; both renderers link it again.
  const plain = a.textContent ?? '';
  if (plain === href && /^https?:\/\/\S+$/i.test(href) && !/[()<>]/.test(href)) return href;
  if (href.toLowerCase() === `mailto:${plain.toLowerCase()}` && /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(plain)) return plain;
  const dest = /[\s()<>]/.test(href) ? `<${href.replace(/[<>]/g, encodeURIComponent)}>` : href;
  return `[${words}](${dest})`;
}

const blank = (c: string | undefined) => c === undefined || /\s/.test(c);

/** Escapes what Markdown would read as markup in a run of text, and only that, so the plain part of
    a mail reads as typed: a backslash before punctuation, a star or an underscore that could open or
    close emphasis, a bracket that would start a link, tildes that could pair, a backtick, an entity. */
function escapeText(s: string): string {
  const tildes = (s.match(/~/g)?.length ?? 0) > 1;
  return s
    .replace(/[\\*_`[~]|&(?=#?\w+;)/g, (c, i: number, all: string) => {
      const before = all[i - 1];
      const after = all[i + 1];
      switch (c) {
        case '\\':
          return /[!-/:-@[-`{-~]/.test(after ?? '') ? '\\\\' : c;
        case '*':
          return blank(before) && blank(after) ? c : '\\*';
        case '_':
          return (/\w/.test(before ?? '') && /\w/.test(after ?? '')) || (blank(before) && blank(after)) ? c : '\\_';
        case '[':
          return /^\[[^\]]*\]\s*[([:]/.test(all.slice(i)) ? '\\[' : c;
        case '~':
          return tildes ? '\\~' : c;
        case '`':
          return '\\`';
      }
      return '\\&';
    })
    .replace(/\u00a0/g, ' ');
}

/** A paragraph's lines escaped where they would start a block: a heading, a quote, a list item, a
    setext rule. Emphasis markers this file wrote never start with these. */
function lineStarts(text: string): string {
  return text
    .split('\n')
    .map((l) =>
      l
        .replace(/^(#{1,6})(?=\s|$)/, '\\$1')
        .replace(/^([>+*-])(?=\s|$)/, '\\$1')
        .replace(/^(\d{1,9})([.)])(?=\s|$)/, '$1\\$2')
        .replace(/^([=-])(?=[=-]*\s*$)/, '\\$1'),
    )
    .join('\n');
}

/** A run of inline Markdown as lines: no space at either end of a line, no line break at the ends
    (a browser's placeholder `<br>` in an empty or ending line). */
function tidy(s: string): string {
  return s
    .split('\n')
    .map((l) => l.trim())
    .join('\n')
    .replace(/^\n+|\n+$/g, '');
}

function longestRun(s: string, c: string): number {
  let best = 0;
  let cur = 0;
  for (const ch of s) {
    cur = ch === c ? cur + 1 : 0;
    best = Math.max(best, cur);
  }
  return best;
}
