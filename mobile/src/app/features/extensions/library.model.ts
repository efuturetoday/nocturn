import type { Block, LibraryCategory, LibraryEntry, WidgetSize } from '../../core/protocol/nocturn-protocol';
import { frameBlock } from '../../shared/blocks/live';
import { sizeOf } from '../../shared/blocks/registry';
import { entryKinds, matches, passes, primaryKind, toolsWord, type Kind, type KindFilter } from './extensions.model';

/**
 * The Library as a shop: what its home, its cards and its product page are made of, from the catalog
 * alone. The shelves are the daemon's categories (`LibraryCatalog.categories`, in their order); what
 * an entry is (a skill, a plugin, an MCP server: `KINDS`) is said first on every card and filters the
 * shelves and the search alike.
 */

/** One shelf: a category and what stands on it, featured first, then by title. */
export interface Shelf {
  id: string;
  label: string;
  entries: LibraryEntry[];
}

/** The shelf of an entry whose category this app was not told about, or that names none. */
export const MORE: LibraryCategory = { id: '', label: 'More' };

/** How many cards a shelf on the home shows before its head offers the rest. */
export const SHELF_CARDS = 4;

/** The shelves in the daemon's order, each with its entries; an empty one is left out, and entries
    on no known shelf stand last, under More. */
export function shelvesOf(categories: readonly LibraryCategory[], entries: readonly LibraryEntry[]): Shelf[] {
  const known = new Set(categories.map((c) => c.id));
  const order = (a: LibraryEntry, b: LibraryEntry) =>
    Number(!!b.featured) - Number(!!a.featured) || a.title.localeCompare(b.title);
  return [...categories, MORE]
    .map((c) => ({
      id: c.id,
      label: c.label,
      entries: entries.filter((e) => (c === MORE ? !known.has(e.category ?? '') : e.category === c.id)).sort(order),
    }))
    .filter((s) => s.entries.length > 0);
}

/** The Featured shelf: the entries the catalog features, in its order, three at most. */
export function featuredOf(entries: readonly LibraryEntry[]): LibraryEntry[] {
  return entries.filter((e) => e.featured).slice(0, 3);
}

/** What a search finds: the words in its title, pitch, description, publisher or tags, of the kind
    chosen, on the shelf chosen (`null`: every shelf). */
export function searchLibrary(
  entries: readonly LibraryEntry[],
  query: string,
  kind: KindFilter,
  category: string | null,
  categories: readonly LibraryCategory[] = [],
): LibraryEntry[] {
  const known = new Set(categories.map((c) => c.id));
  return entries
    .filter(
      (e) => category === null || (e.category ?? '') === category || (category === '' && !known.has(e.category ?? '')),
    )
    .filter((e) => passes(entryKinds(e), kind))
    .filter((e) => matches(query, e.id, e.title, e.pitch, e.description, e.publisher, ...(e.tags ?? [])))
    .sort((a, b) => a.title.localeCompare(b.title));
}

/** One line of what it does for you: the pitch, else the description's first sentence. */
export function pitchOf(e: LibraryEntry): string {
  if (e.pitch) return e.pitch;
  const m = /^.*?[.!?](?=\s|$)/.exec(e.description.trim());
  return m ? m[0] : e.description.trim();
}

/** What it is, first: its kind (a plugin that brings a skill is a plugin). */
export function kindOf(e: LibraryEntry): Kind {
  return primaryKind(entryKinds(e)) ?? 'skill';
}

/** What it brings beside what it is, for a card's second fact: `2 widgets · 1 tool`, `3 tools ·
    instructions`, `Instructions only` (a skill), `Tools once connected` (a server whose tools the
    catalog does not list). */
export function bringsWords(e: LibraryEntry): string {
  const kinds = entryKinds(e);
  const kind = kindOf(e);
  const widgets = e.templates?.length ?? 0;
  const tools = e.tools?.length ?? 0;
  const words: string[] = [];
  if (widgets) words.push(widgets === 1 ? '1 widget' : `${widgets} widgets`);
  if (tools) words.push(toolsWord(tools));
  else if (kind === 'mcp') words.push('Tools once connected');
  if (kind !== 'skill' && kinds.includes('skill')) words.push('instructions');
  if (kind === 'skill') return 'Instructions only';
  const text = words.join(' · ');
  return text.charAt(0).toUpperCase() + text.slice(1);
}

/** One widget drawn from its template's demo answer: what the card and the product page show. */
export interface Preview {
  /** The template's id. */
  id: string;
  block: Block;
  size: WidgetSize;
}

/** The entry's widgets as their templates draw them from demo data, at their kind's own size: a
    live view's frame as a block (`frameBlock`), the same the Home panel draws. */
export function previewsOf(e: LibraryEntry): Preview[] {
  return (e.templates ?? []).flatMap((t) =>
    t.preview
      ? [{ id: t.id, block: frameBlock(t.preview.view, t.preview.model, t.title), size: sizeOf(t.preview.view) }]
      : [],
  );
}

/** The household's profile fields, as a person says them. */
const PROFILE_WORDS: Record<string, string> = {
  places: 'Your places (home, work …)',
  language: 'Your language',
  units: 'Your units',
  timeZone: 'Your time zone',
};

export function profileWords(field: string): string {
  return PROFILE_WORDS[field] ?? field;
}

/** One thing a person needs before it works, from what it declares. */
export interface Need {
  what: string;
  /** Where it comes from, or how it is given. */
  how?: string;
}

/** What you need: the settings it asks for, the secrets its host holds for it (a key, a token), a
    sign-in, and the household's fields it reads. Empty: it works once installed. */
export function needsOf(e: LibraryEntry): Need[] {
  const out: Need[] = [];
  for (const s of e.settings ?? []) {
    out.push({ what: s.label || s.name, how: s.example ? `e.g. ${s.example}` : undefined });
  }
  const oauth = (e.scopes ?? []).length > 0;
  for (const c of e.secrets ?? []) {
    // A secret an OAuth sign-in fills is the sign-in, said once below.
    if (oauth && e.carries.includes('plugin') && /oauth/i.test(c.name)) continue;
    const host = c.host && !c.host.startsWith('{{') ? c.host : '';
    out.push({
      what: c.label || c.name,
      how: host ? `one of your secrets, sent only to ${host}` : 'one of your secrets',
    });
  }
  if (oauth) {
    out.push({
      what: e.carries.includes('mcp')
        ? `A sign-in to ${e.title}`
        : 'An account connected on the machine running Nocturn',
      how: `asks for ${(e.scopes ?? []).join(', ')}`,
    });
  }
  for (const f of e.profile ?? []) {
    out.push({ what: profileWords(f), how: 'shared with it under Settings → Household' });
  }
  return out;
}

/** The fact table's version line: the plugin's own version and the catalog's revision. */
export function versionWords(e: LibraryEntry): string {
  const parts = [e.version ? `v${e.version}` : '', e.serial ? `revision ${e.serial}` : ''].filter(Boolean);
  return parts.join(' · ') || '—';
}
