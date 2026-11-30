import { describe, expect, it } from 'vitest';
import { renderMarkdown, renderOutgoing } from './markdown';

describe('renderMarkdown', () => {
  it('joins a wrapped paragraph instead of breaking it mid-sentence', () => {
    const html = renderMarkdown('so the phone words the\nquestion itself');
    expect(html).not.toContain('<br');
    expect(html).toContain('words the\nquestion itself');
  });

  it('still ends a paragraph at a blank line', () => {
    expect(renderMarkdown('one\n\ntwo').match(/<p>/g)?.length).toBe(2);
  });

  it('never renders an image, only a link to it', () => {
    expect(renderMarkdown('![x](https://example.com/a.png)')).not.toContain('<img');
  });
});

/** The HTML as Angular's [innerHTML] would leave it is not what is checked here: the outgoing renderer
    must be safe on its own, as the daemon's is (internal/mail/render_internal_test.go). */
describe('renderOutgoing', () => {
  it('draws what the editor writes, a line break kept as one', () => {
    const html = renderOutgoing('Hi **Alice**, *thanks*.\n\n- one\n- two\n\n> quoted\n\nBest,\nSam');
    expect(html).toContain('<strong>Alice</strong>');
    expect(html).toContain('<em>thanks</em>');
    expect(html).toContain('<li>one</li>');
    expect(html).toContain('<blockquote>');
    expect(html).toContain('Best,<br>');
  });

  it('shows raw HTML as the text it is, inline or as a block', () => {
    for (const md of [
      '<script>alert(1)</script>',
      'Hello <script>alert(1)</script> there',
      '<img src=x onerror=alert(1)>',
      '<div>\n<iframe src="https://evil.example"></iframe>\n</div>',
    ]) {
      const html = renderOutgoing(md);
      for (const bad of ['<script', '<img', '<iframe', '<div']) expect(html, md).not.toContain(bad);
      expect(html, md).toContain('&lt;');
    }
  });

  it('keeps a link only to the web or an address; a picture is a link to it', () => {
    for (const md of [
      '[click](javascript:alert(1))',
      '[click](data:text/html;base64,PHNjcmlwdD4=)',
      '[click](/relative)',
      '![click](javascript:alert(1))',
      '[click][r]\n\n[r]: javascript:alert(1)',
    ]) {
      const html = renderOutgoing(md);
      expect(html, md).not.toContain('href');
      expect(html, md).toContain('click');
    }
    expect(renderOutgoing('[mail](mailto:ich@firma.de)')).toContain('<a href="mailto:ich@firma.de">mail</a>');
    expect(renderOutgoing('see https://example.com/x')).toContain('<a href="https://example.com/x">');
    const pic = renderOutgoing('![plan](https://example.com/p.png)');
    expect(pic).not.toContain('<img');
    expect(pic).toContain('<a href="https://example.com/p.png">plan</a>');
  });
});
