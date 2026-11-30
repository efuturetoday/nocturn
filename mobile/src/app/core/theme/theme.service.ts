import { DOCUMENT, Injectable, effect, inject, signal } from '@angular/core';
import { Capacitor } from '@capacitor/core';
import { Keyboard, KeyboardStyle } from '@capacitor/keyboard';
import { Preferences } from '@capacitor/preferences';
import { StatusBar, Style } from '@capacitor/status-bar';

/** What the owner chose under Settings → Appearance. */
export type Appearance = 'system' | 'light' | 'dark';

export const APPEARANCES: readonly Appearance[] = ['system', 'light', 'dark'];

const KEY = 'nocturn.appearance';

/**
 * The appearance setting, applied as a class on <html>.
 *
 * The theme switches light and dark in one place, layer 2 (src/theme/2-semantic.css and the
 * generated 2-derived.css): `.light` or `.dark` on the root element forces a mode, and no class
 * means System, which the stylesheet resolves through prefers-color-scheme on its own. So System
 * needs no listener here, and the first paint before this service runs is already right for the
 * phone's own setting.
 *
 * The choice is stored in Capacitor Preferences (UserDefaults / SharedPreferences, localStorage in a
 * browser) and read back at start-up. The native status bar and keyboard follow the mode actually
 * shown.
 */
@Injectable({ providedIn: 'root' })
export class ThemeService {
  private readonly root = inject(DOCUMENT).documentElement;
  private readonly _appearance = signal<Appearance>('system');
  /** The stored choice: system, light or dark. */
  readonly appearance = this._appearance.asReadonly();

  private readonly media = globalThis.matchMedia?.('(prefers-color-scheme: light)');
  private readonly _systemLight = signal(this.media?.matches ?? false);
  private readonly _palette = signal(0);
  /**
   * A number that changes whenever the colours on the page may have: the choice, the phone's own
   * setting, or the root's class however it was changed. What draws with colours it read once (a
   * chart, a diagram, a sandboxed page) draws again when it does.
   */
  readonly palette = this._palette.asReadonly();

  constructor() {
    // Only a change of what is drawn counts: Ionic puts classes of its own on the root all the time.
    let drawn = this.drawnColours();
    const repaint = (): void => {
      const now = this.drawnColours();
      if (now === drawn) return;
      drawn = now;
      this._palette.update((n) => n + 1);
    };
    this.media?.addEventListener?.('change', (e) => {
      this._systemLight.set(e.matches);
      repaint();
    });
    if (typeof MutationObserver === 'function')
      new MutationObserver(repaint).observe(this.root, { attributes: true, attributeFilter: ['class'] });
    effect(() => {
      const a = this._appearance();
      this.root.classList.toggle('light', a === 'light');
      this.root.classList.toggle('dark', a === 'dark');
      if (Capacitor.isNativePlatform()) {
        // Style.Dark means light icons, for a dark page.
        const dark = this.isDark();
        void StatusBar.setStyle({ style: dark ? Style.Dark : Style.Light });
        void Keyboard.setStyle({ style: dark ? KeyboardStyle.Dark : KeyboardStyle.Light }).catch(() => undefined);
      }
    });
  }

  /** What the page is drawn in: its colour scheme and its page and text colours. */
  private drawnColours(): string {
    if (typeof getComputedStyle !== 'function') return '';
    const style = getComputedStyle(this.root);
    return [style.colorScheme, style.getPropertyValue('--n-bg'), style.getPropertyValue('--n-text')].join('|');
  }

  /** True when the page is drawn dark right now, whichever way that was decided. */
  isDark(): boolean {
    const a = this._appearance();
    return a === 'dark' || (a === 'system' && !this._systemLight());
  }

  /** Read the stored choice. Called once at start-up; an unknown or missing value is System. */
  async restore(): Promise<void> {
    const { value } = await Preferences.get({ key: KEY });
    this._appearance.set(isAppearance(value) ? value : 'system');
  }

  /** Apply a choice at once and remember it. */
  async set(appearance: Appearance): Promise<void> {
    this._appearance.set(appearance);
    await Preferences.set({ key: KEY, value: appearance });
  }
}

function isAppearance(v: string | null): v is Appearance {
  return v === 'system' || v === 'light' || v === 'dark';
}
