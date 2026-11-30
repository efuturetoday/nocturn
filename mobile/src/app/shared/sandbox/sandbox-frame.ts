import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  ViewEncapsulation,
  afterNextRender,
  booleanAttribute,
  computed,
  effect,
  inject,
  input,
  signal,
} from '@angular/core';
import { ThemeService } from '../../core/theme/theme.service';
import { nextTask, readTheme, type ThemeColours } from '../tokens';
import { frameFonts } from './fonts';
import {
  FRAME_SANDBOX,
  MAX_INLINE_HEIGHT,
  MIN_HEIGHT,
  PREVIEW_HEIGHT,
  PREVIEW_SANDBOX,
  clampHeight,
  framePage,
} from './frame';

/**
 * Untrusted HTML, shown: the page in a sandboxed `srcdoc` frame that reaches nothing (frame.ts says
 * what holds it in). One part for whatever shows a page it did not write: a chat's html block today,
 * a widget's own view later. It takes the page, a name and whether its scripts run, nothing else, and
 * takes back nothing but the height the page asks for, from that frame's own window, clamped.
 *
 * Its scripts run only when `scripts` says so; until then the frame has no sandbox token at all, so
 * the page is its markup and style, drawn `PREVIEW_HEIGHT` tall (it cannot say its height without a
 * script). A page's script runs on the app's own thread: one that never ends freezes the app.
 *
 * The frame is made by hand, so its sandbox is set before it has a document: bound through a
 * template, Angular would sanitise the page's scripts away, and the order of attributes would not be
 * ours to decide.
 */
@Component({
  selector: 'n-sandbox-frame',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: '',
  styleUrl: './sandbox-frame.scss',
  // The frame is made by hand, so it carries no emulated-encapsulation attribute: its rules are
  // scoped by the element's own name instead.
  encapsulation: ViewEncapsulation.None,
  host: { '[style.height.px]': 'shownHeight()' },
})
export class NSandboxFrame {
  /** The page, as it was written. */
  readonly html = input.required<string>();
  /** What the frame is called to a screen reader. */
  readonly label = input('');
  /** Full screen: the page may be as tall as the screen allows. */
  readonly full = input(false, { transform: booleanAttribute });
  /** The page's scripts run. Off unless asked for: a page that does not run cannot hang the app. */
  readonly scripts = input(false, { transform: booleanAttribute });

  /** The height the running page asked for, clamped. */
  protected readonly height = signal(MIN_HEIGHT);
  protected readonly shownHeight = computed(() =>
    this.scripts() ? this.height() : this.full() ? fullHeight() : PREVIEW_HEIGHT,
  );
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly theme = inject(ThemeService);
  private frame: HTMLIFrameElement | null = null;
  private generation = 0;

  constructor() {
    const onMessage = (e: MessageEvent): void => {
      if (!this.frame || e.source !== this.frame.contentWindow) return;
      const max = this.full() ? fullHeight() : MAX_INLINE_HEIGHT;
      const h = clampHeight(e.data, max);
      if (h != null && h !== this.height()) this.height.set(h);
    };
    window.addEventListener('message', onMessage);
    inject(DestroyRef).onDestroy(() => {
      window.removeEventListener('message', onMessage);
      this.frame?.remove();
    });
    let rendered = false;
    afterNextRender(() => {
      rendered = true;
      void this.mount(this.html(), this.scripts());
    });
    effect(() => {
      const html = this.html();
      const scripts = this.scripts();
      this.theme.palette();
      if (rendered) void this.mount(html, scripts);
    });
  }

  private async mount(html: string, scripts: boolean): Promise<void> {
    const gen = ++this.generation;
    const [fonts] = await Promise.all([frameFonts(), nextTask()]);
    if (gen !== this.generation) return;
    this.frame?.remove();
    this.height.set(MIN_HEIGHT);
    this.frame = makeFrame(html, readTheme(), this.label(), scripts, fonts);
    this.host.replaceChildren(this.frame);
  }
}

/** How tall a page may be in full screen: the screen, less the cap line. */
function fullHeight(): number {
  return Math.max(window.innerHeight - 120, MIN_HEIGHT);
}

/**
 * The frame for a page: sandbox (scripts only when `scripts`), no referrer, no permissions, a name,
 * then the document.
 */
export function makeFrame(
  html: string,
  theme: ThemeColours,
  label: string,
  scripts = false,
  fonts = '',
): HTMLIFrameElement {
  const f = document.createElement('iframe');
  f.setAttribute('sandbox', scripts ? FRAME_SANDBOX : PREVIEW_SANDBOX);
  f.setAttribute('referrerpolicy', 'no-referrer');
  f.setAttribute('allow', '');
  f.setAttribute('title', label || 'Page preview');
  f.srcdoc = framePage(html, {
    dark: theme.dark,
    bg: theme.bg,
    fg: theme.text,
    muted: theme.muted,
    line: theme.rule,
    sans: theme.sans,
    mono: theme.mono,
    fonts,
  });
  return f;
}
