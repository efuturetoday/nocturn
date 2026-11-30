/**
 * The app's colours and fonts as concrete values, read from the layer-2 roles (`--n-*`) on the root,
 * for what cannot read the app's custom properties itself: a chart library, a diagram library, a
 * sandboxed page. Read anew for every render, so light and dark follow the appearance.
 */
export interface ThemeColours {
  dark: boolean;
  bg: string;
  surface: string;
  fill: string;
  text: string;
  muted: string;
  faint: string;
  rule: string;
  ruleStrong: string;
  sans: string;
  mono: string;
}

/** The roles read, by the custom property each comes from. */
const ROLES: Record<Exclude<keyof ThemeColours, 'dark'>, string> = {
  bg: '--n-bg',
  surface: '--n-surface',
  fill: '--n-fill',
  text: '--n-text',
  muted: '--n-text-muted',
  faint: '--n-text-faint',
  rule: '--n-rule',
  ruleStrong: '--n-rule-strong',
  sans: '--n-font-sans',
  mono: '--n-font-mono',
};

/**
 * Read the colours from an element's computed style (the document root by default). Dark is what
 * the page is drawn in (its `color-scheme`), not the setting, so the two cannot disagree.
 */
export function readTheme(el: Element = document.documentElement): ThemeColours {
  const style = getComputedStyle(el);
  const out = { dark: style.colorScheme.trim() === 'dark' } as ThemeColours;
  for (const [key, prop] of Object.entries(ROLES) as [Exclude<keyof ThemeColours, 'dark'>, string][]) {
    out[key] = style.getPropertyValue(prop).trim();
  }
  return out;
}

/** Resolve after the current task: the appearance's class lands on <html> in the same round of
    effects, so colours are read after it. */
export function nextTask(): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, 0));
}
