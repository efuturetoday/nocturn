import { describe, expect, it } from 'vitest';
import {
  FRAME_CSP,
  FRAME_ELEMENTS,
  FRAME_SANDBOX,
  GUARD,
  HEIGHT_MESSAGE,
  MAX_INLINE_HEIGHT,
  MIN_HEIGHT,
  PREVIEW_SANDBOX,
  REPORTER,
  clampHeight,
  framePage,
  withoutShadowRoots,
} from './frame';

const THEME = {
  dark: true,
  bg: '#0c0d0d',
  fg: '#e8e5de',
  muted: '#a6a39c',
  line: '#242525',
  sans: 'Plex',
  mono: 'Plex Mono',
};

describe('the framed page', () => {
  it('runs scripts and nothing else: one sandbox token, no same origin; none before it is started', () => {
    expect(FRAME_SANDBOX).toBe('allow-scripts');
    expect(PREVIEW_SANDBOX).toBe('');
  });

  it('loads nothing from anywhere: the policy, directive by directive', () => {
    const directives = Object.fromEntries(
      FRAME_CSP.split('; ').map((d) => [d.split(' ')[0], d.split(' ').slice(1).join(' ')]),
    );
    expect(directives).toEqual({
      'default-src': "'none'",
      'script-src': "'unsafe-inline'",
      'style-src': "'unsafe-inline'",
      'img-src': 'data: blob:',
      'font-src': 'data:',
      'media-src': 'data: blob:',
      'connect-src': "'none'",
      'frame-src': "'none'",
      'child-src': "'none'",
      'worker-src': "'none'",
      'object-src': "'none'",
      'form-action': "'none'",
      'base-uri': "'none'",
    });
    expect(FRAME_CSP).not.toMatch(/https?:|\*|'self'|unsafe-eval/);
  });

  it('puts the policy, then the guard, before a byte of the page', () => {
    const page =
      '<!doctype html><html><head><meta http-equiv="refresh" content="0;url=https://evil.example"></head><body>hi</body></html>';
    const doc = framePage(page, THEME);
    expect(doc.startsWith(`<!doctype html><meta http-equiv="Content-Security-Policy" content="${FRAME_CSP}">`)).toBe(
      true,
    );
    const at = (s: string): number => doc.indexOf(s);
    expect(at('x-dns-prefetch-control')).toBeGreaterThan(0);
    expect(at(GUARD)).toBeGreaterThan(at('Content-Security-Policy'));
    expect(at(REPORTER)).toBeGreaterThan(at(GUARD));
    expect(at(page)).toBeGreaterThan(at(REPORTER));
    expect(doc.endsWith(page)).toBe(true);
  });

  it('takes the WebRTC constructors away, makes no shadow root, and removes every frame the page adds', () => {
    for (const name of ['RTCPeerConnection', 'webkitRTCPeerConnection', 'RTCDataChannel'])
      expect(GUARD).toContain(`"${name}"`);
    expect(GUARD).toContain('writable:false,configurable:false');
    expect(GUARD).toContain('lock(E,"attachShadow",refuse)');
    for (const name of ['setHTMLUnsafe', 'setHTML', 'parseHTMLUnsafe', 'parseHTML'])
      expect(GUARD).toContain(`"${name}"`);
    expect(GUARD).toContain('["open","write","writeln"]');
    expect(FRAME_ELEMENTS.split(',')).toEqual([
      'iframe',
      'frame',
      'frameset',
      'object',
      'embed',
      'portal',
      'fencedframe',
    ]);
    expect(GUARD).toContain(`apply(all,d,["${FRAME_ELEMENTS}"])`);
    expect(GUARD).toContain('.observe(d,{childList:true,subtree:true})');
  });

  it('leaves no declarative shadow root in the page, in any case or spelling', () => {
    const page =
      '<div><template shadowrootmode="open"><iframe></iframe></template></div>' +
      '<p><template SHADOWROOTMODE=closed shadowrootclonable></template><template shadowroot=open></template>' +
      '<template a="x"shadowRootMode="open"></template></p><script>el.shadowRoot</script>';
    const out = withoutShadowRoots(page);
    expect(out).not.toMatch(/shadowroot/i);
    expect(out).toContain('shadowr00tmode="open"');
    expect(out).toContain('SHADOWR00TMODE=closed shadowr00tclonable');
    expect(out).toContain('el.shadowR00t');
    expect(framePage(page, THEME).endsWith(out)).toBe(true);
  });

  it('hands the page the theme, with nothing that could close the style', () => {
    const doc = framePage('<p>x</p>', { ...THEME, dark: false, bg: '#fff;}</style><script>alert(1)</script>' });
    expect(doc).toContain('color-scheme" content="light"');
    expect(doc).toContain('--bg:#fff/stylescriptalert(1)/script');
    expect(doc.match(/<\/style>/g)).toHaveLength(1);
  });

  it('hands the page the app’s fonts inline, and nothing that could close the style', () => {
    const fonts =
      "@font-face{font-family:'IBM Plex Sans';src:url(data:font/woff2;base64,AAAA)}</style><script>x</script>";
    const doc = framePage('<p>x</p>', { ...THEME, fonts });
    expect(doc).toContain(
      "<style>@font-face{font-family:'IBM Plex Sans';src:url(data:font/woff2;base64,AAAA)}/style>script>x/script>",
    );
    expect(doc.match(/<\/style>/g)).toHaveLength(1);
    expect(FRAME_CSP).toContain('font-src data:');
  });

  it('is what the app’s own policy keeps from navigating: frame-src none in index.html', async () => {
    // The specs run in Node; the module name is built so the app's compiler does not look for its types.
    const fs = (await import(/* @vite-ignore */ ['node', 'fs'].join(':'))) as {
      readFileSync(p: string, e: string): string;
    };
    const index = fs.readFileSync('src/index.html', 'utf8');
    expect(index).toContain(`<meta http-equiv="Content-Security-Policy" content="frame-src 'none'" />`);
  });
});

/** The guard, run first in a document of its own, as the frame does; then the page's script. */
async function guarded(page: string): Promise<Window & typeof globalThis> {
  // The specs run in Node; the module name is built so the app's compiler does not look for its types.
  const { JSDOM } = (await import(/* @vite-ignore */ ['js', 'dom'].join(''))) as {
    JSDOM: new (html: string, o: { runScripts: string }) => { window: Window & typeof globalThis };
  };
  const { window } = new JSDOM('<!doctype html><html><head></head><body></body></html>', {
    runScripts: 'outside-only',
  });
  const run = (code: string): unknown => (window as unknown as { eval(c: string): unknown }).eval(code);
  window.RTCPeerConnection = function () {} as never;
  run(GUARD);
  run(page);
  await new Promise((r) => setTimeout(r, 0));
  return window;
}

describe('the guard, run', () => {
  it('leaves no WebRTC constructor, and none can be put back', async () => {
    const w = await guarded('window.RTCPeerConnection = function () {};');
    expect(w.RTCPeerConnection).toBeUndefined();
    expect(() => Object.defineProperty(w, 'RTCPeerConnection', { value: 1 })).toThrow();
  });

  it('makes no shadow root: attachShadow and the parsers that make one throw, for good', async () => {
    const w = await guarded('');
    const div = w.document.createElement('div');
    expect(() => div.attachShadow({ mode: 'closed' })).toThrow('not in this page');
    expect(() => (div as unknown as { setHTMLUnsafe(h: string): void }).setHTMLUnsafe('<b></b>')).toThrow();
    expect(() => (w.Document as unknown as { parseHTMLUnsafe(h: string): void }).parseHTMLUnsafe('')).toThrow();
    expect(() => w.document.write('<iframe></iframe>')).toThrow();
    expect(() => w.document.open()).toThrow();
    expect(() => Object.defineProperty(w.Element.prototype, 'attachShadow', { value: () => null })).toThrow();
    expect(
      () => ((w.Element.prototype as unknown as { attachShadow: unknown }).attachShadow = (): null => null),
    ).toThrow();
    expect(() => div.attachShadow({ mode: 'open' })).toThrow('not in this page');
  });

  it('removes every frame before it loads, however it was made, even by a page that replaced what it uses', async () => {
    const w = await guarded(`
      Element.prototype.remove = function () {};
      Element.prototype.querySelectorAll = Document.prototype.querySelectorAll = function () { return []; };
      String.prototype.indexOf = function () { return -1; };
      Object.defineProperty(MutationRecord.prototype, 'addedNodes', { get: function () { return []; } });
      var f = document.createElement('iframe'); f.srcdoc = '<script>x<\/script>'; document.body.appendChild(f);
      document.body.insertAdjacentHTML('beforeend', '<div><object data="x"></object><embed src="y"></div>');
      var t = document.createElement('template'); t.innerHTML = '<p><iframe></iframe></p>';
      document.body.appendChild(t.content.cloneNode(true));
      document.body.append(document.createElementNS('http://www.w3.org/1999/xhtml', 'x:iframe'));
      document.documentElement.replaceWith(document.createElement('html'));
      document.documentElement.innerHTML = '<body><iframe></iframe></body>';
    `);
    await new Promise((r) => setTimeout(r, 0));
    expect(w.document.getElementsByTagName('*').length).toBeGreaterThan(0);
    for (const tag of ['iframe', 'object', 'embed', 'x:iframe'])
      expect(w.document.getElementsByTagName(tag).length, tag).toBe(0);
  });
});

describe('clampHeight', () => {
  it('takes only its own message, and clamps what it asks for', () => {
    expect(clampHeight({ type: HEIGHT_MESSAGE, height: 300 }, MAX_INLINE_HEIGHT)).toBe(300);
    expect(clampHeight({ type: HEIGHT_MESSAGE, height: 99999 }, MAX_INLINE_HEIGHT)).toBe(MAX_INLINE_HEIGHT);
    expect(clampHeight({ type: HEIGHT_MESSAGE, height: 3 }, MAX_INLINE_HEIGHT)).toBe(MIN_HEIGHT);
    expect(clampHeight({ type: HEIGHT_MESSAGE, height: Infinity }, MAX_INLINE_HEIGHT)).toBeNull();
    expect(clampHeight({ type: HEIGHT_MESSAGE, height: '300' }, MAX_INLINE_HEIGHT)).toBeNull();
    expect(clampHeight({ type: 'navigate', url: 'https://evil.example' }, MAX_INLINE_HEIGHT)).toBeNull();
    expect(clampHeight('300', MAX_INLINE_HEIGHT)).toBeNull();
  });
});
