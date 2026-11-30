import { describe, expect, it } from 'vitest';
import { renderOutgoing } from '../markdown';
import { markdownOf } from './rich-text-markdown';

/** Markdown loaded as the editor loads it (the outgoing renderer's HTML), and written back. */
function roundTrip(md: string): string {
  const el = document.createElement('div');
  el.innerHTML = renderOutgoing(md);
  return markdownOf(el);
}

/** What a contenteditable holds after the browser's own commands, written out. */
function fromHtml(html: string): string {
  const el = document.createElement('div');
  el.innerHTML = html;
  return markdownOf(el);
}

describe('the rich text editor’s Markdown', () => {
  it('keeps what the editor writes through a load and a save', () => {
    for (const md of [
      'Hi **Alice**, *thanks*.',
      '- one\n- two\n- three',
      '1. first\n2. second',
      '3. third\n4. fourth',
      '[the menu](https://example.com/menu?a=1&b=2)',
      '> quoted\n> and more',
      'Best,\nSam',
      'see https://example.com/x and write to ich@firma.de',
      '[mail me](mailto:ich@firma.de)',
      '- the *lemon tart*\n- **bold** item\n  under it',
      '- outer\n  - inner',
      '# A heading',
      '`code` in a line',
      '```\nblock\n```',
      'a ~~strike~~ through',
      '| a | b |\n| --- | --- |\n| 1 | 2 |',
    ]) {
      expect(roundTrip(md), md).toBe(md);
    }
  });

  it('keeps the demo mail as written', () => {
    const md =
      'Hi Alice,\n\nthank you. **Friday works for us** — we would love to come.\n\n' +
      '- the *lemon tart* you liked\n- berries\n\nLooking forward to it,\nSam';
    expect(roundTrip(md)).toBe(md);
  });

  it('writes the browser’s own markup as Markdown', () => {
    expect(fromHtml('<p>a <b>bold</b> and <i>slanted</i> word</p><p>next</p>')).toBe(
      'a **bold** and *slanted* word\n\nnext',
    );
    expect(fromHtml('loose words<div>a line</div><div><br></div><div>after</div>')).toBe(
      'loose words\n\na line\n\nafter',
    );
    expect(fromHtml('<p>one<br>two<br></p>')).toBe('one\ntwo');
    expect(fromHtml('<ul><li>a</li><li><b>b</b></li></ul>')).toBe('- a\n- **b**');
    expect(fromHtml('<blockquote><p>q</p><p>r</p></blockquote>')).toBe('> q\n>\n> r');
    expect(fromHtml('<p><span style="font-weight: 700;">x</span> y</p>')).toBe('**x** y');
    expect(fromHtml('<p><b> spaced </b>word</p>')).toBe('**spaced** word');
    expect(fromHtml('<p>a&nbsp;&nbsp;b</p>')).toBe('a  b');
  });

  it('keeps a link only to the web or an address, as the daemon sends one', () => {
    expect(fromHtml('<p><a href="javascript:alert(1)">click</a></p>')).toBe('click');
    expect(fromHtml('<p><a href="/relative">here</a></p>')).toBe('here');
    expect(fromHtml('<p><a href="https://example.com/a b">space</a></p>')).toBe('[space](<https://example.com/a b>)');
  });

  it('escapes what Markdown would read as markup, and nothing else', () => {
    expect(fromHtml('<p>5 * 3 = 15, a*b, snake_case and _under_</p>')).toBe(
      '5 * 3 = 15, a\\*b, snake_case and \\_under\\_',
    );
    expect(fromHtml('<p>[x](y) but [just brackets]</p>')).toBe('\\[x](y) but [just brackets]');
    expect(fromHtml('<p># not a heading</p><p>- not a list</p><p>1. not numbered</p><p>&gt; not quoted</p>')).toBe(
      '\\# not a heading\n\n\\- not a list\n\n1\\. not numbered\n\n\\> not quoted',
    );
    expect(fromHtml('<p>C:\\Users and \\*</p>')).toBe('C:\\Users and \\\\\\*');
    expect(fromHtml('<p>&lt;b&gt;as typed&lt;/b&gt;</p>')).toBe('<b>as typed</b>');
    // Each comes back as typed once rendered.
    for (const typed of ['5 * 3 = 15, a*b, snake_case and _under_', '# not a heading', '1. not numbered']) {
      const el = document.createElement('div');
      el.innerHTML = renderOutgoing(fromHtml(`<p>${typed}</p>`));
      expect(el.textContent!.trim()).toBe(typed);
    }
  });
});
