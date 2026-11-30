import { TestBed } from '@angular/core/testing';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import { FRAME_CSP, HEIGHT_MESSAGE, MAX_INLINE_HEIGHT, PREVIEW_HEIGHT } from './frame';
import { NSandboxFrame, makeFrame } from './sandbox-frame';
import type { ThemeColours } from '../tokens';

const THEME: ThemeColours = {
  dark: true,
  bg: '#0c0d0d',
  surface: '#151616',
  fill: '#242525',
  text: '#e8e5de',
  muted: '#a6a39c',
  faint: '#858379',
  rule: '#242525',
  ruleStrong: '#3a3b3b',
  sans: 'Plex',
  mono: 'Plex Mono',
};

const settle = (): Promise<void> => new Promise((r) => setTimeout(r, 10));

describe('n-sandbox-frame', () => {
  // The frame's fonts are read from the app's files, which a spec has none of.
  beforeAll(() => vi.stubGlobal('fetch', () => Promise.reject(new Error('no files here'))));

  it('runs no script unless asked: a frame without a sandbox token', () => {
    expect(makeFrame('<script>for(;;){}</script>', THEME, 'Loop').getAttribute('sandbox')).toBe('');
  });

  it('is sandboxed to scripts alone, sends no referrer, and carries the policy in its document', () => {
    const f = makeFrame('<script>parent.document.title = "x"</script>', THEME, 'Calculator', true);
    expect(f.getAttribute('sandbox')).toBe('allow-scripts');
    expect(f.getAttribute('sandbox')).not.toContain('allow-same-origin');
    expect(f.getAttribute('referrerpolicy')).toBe('no-referrer');
    expect(f.getAttribute('allow')).toBe('');
    expect(f.getAttribute('title')).toBe('Calculator');
    expect(f.srcdoc).toContain(`<meta http-equiv="Content-Security-Policy" content="${FRAME_CSP}">`);
    expect(f.srcdoc.indexOf(FRAME_CSP)).toBeLessThan(f.srcdoc.indexOf('parent.document.title'));
    expect(f.hasAttribute('src')).toBe(false);
  });

  it('draws a page that does not run at the preview height, and ignores what it says', async () => {
    const fixture = TestBed.createComponent(NSandboxFrame);
    fixture.componentRef.setInput('html', '<p>hello</p>');
    fixture.detectChanges();
    await settle();
    const host = fixture.nativeElement as HTMLElement;
    const frame = host.querySelector('iframe')!;
    expect(frame.getAttribute('sandbox')).toBe('');
    window.dispatchEvent(
      new MessageEvent('message', { data: { type: HEIGHT_MESSAGE, height: 400 }, source: frame.contentWindow }),
    );
    fixture.detectChanges();
    expect(host.style.height).toBe(`${PREVIEW_HEIGHT}px`);
    fixture.destroy();
  });

  it('mounts its frame, and takes a height only from that frame’s own window, clamped', async () => {
    const fixture = TestBed.createComponent(NSandboxFrame);
    fixture.componentRef.setInput('html', '<p>hello</p>');
    fixture.componentRef.setInput('label', 'Page: hello');
    fixture.componentRef.setInput('scripts', true);
    fixture.detectChanges();
    await settle();
    const host = fixture.nativeElement as HTMLElement;
    const frame = host.querySelector('iframe')!;
    expect(frame).not.toBeNull();
    expect(frame.getAttribute('sandbox')).toBe('allow-scripts');

    window.dispatchEvent(new MessageEvent('message', { data: { type: HEIGHT_MESSAGE, height: 400 }, source: window }));
    fixture.detectChanges();
    expect(host.style.height).toBe('120px'); // from another window: ignored

    window.dispatchEvent(
      new MessageEvent('message', { data: { type: HEIGHT_MESSAGE, height: 99999 }, source: frame.contentWindow }),
    );
    fixture.detectChanges();
    expect(host.style.height).toBe(`${MAX_INLINE_HEIGHT}px`);
    fixture.destroy();
  });
});
