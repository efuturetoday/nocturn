import { signal, type Signal } from '@angular/core';
import type { LucideIconData } from '@lucide/angular';

/**
 * A glyph is any icon of Lucide, named by the template (`Decor.glyph`: "cloud-rain"); the daemon
 * holds the name to Lucide's list (internal/widget/lucide_icons.txt). The app does not carry the
 * icons: one is fetched when a glance first names it, from `public/glyphs/<name>.json` (the shapes
 * of the icon, written from @lucide/angular by scripts/lucide-glyphs.mjs), and kept for the session,
 * so the initial bundle is the same however many icons there are. A name that is none of Lucide's, or
 * a file that cannot be had, draws nothing.
 */
const NAME = /^[a-z0-9]+(?:-[a-z0-9]+)*$/;

const NONE: Signal<LucideIconData | null> = signal(null).asReadonly();
const loaded = new Map<string, ReturnType<typeof signal<LucideIconData | null>>>();

/** The icon a model names, as a signal that holds it once it has arrived: null for none, for a name
    this app does not know (a newer daemon) and while it is on its way. Asking again does not fetch again. */
export function glyphIcon(name: unknown): Signal<LucideIconData | null> {
  if (typeof name !== 'string' || !NAME.test(name)) return NONE;
  let icon = loaded.get(name);
  if (!icon) {
    icon = signal<LucideIconData | null>(null);
    loaded.set(name, icon);
    void fetchIcon(name).then((data) => {
      if (data) icon!.set(data);
      else loaded.delete(name); // a failed fetch is tried again by the next glance that asks
    });
  }
  return icon.asReadonly();
}

async function fetchIcon(name: string): Promise<LucideIconData | null> {
  try {
    const res = await fetch(new URL(`glyphs/${name}.json`, document.baseURI));
    if (!res.ok) return null;
    const node: unknown = await res.json();
    return Array.isArray(node) ? ({ name, size: 24, node } as LucideIconData) : null;
  } catch {
    return null;
  }
}

/** What a screen reader hears a glyph called: its name, as words ("cloud rain"). */
export function glyphLabel(name: string): string {
  return name.replaceAll('-', ' ');
}
