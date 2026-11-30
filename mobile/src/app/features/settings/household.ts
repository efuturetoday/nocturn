import type { Place, Profile } from '../../core/protocol/nocturn-protocol';

/** A place's sub-line: its address, and its coordinates when it has them, or that it has none. */
export function placeSub(p: Place): string {
  const at = p.lat !== undefined && p.lon !== undefined ? `${p.lat.toFixed(4)}, ${p.lon.toFixed(4)}` : 'no coordinates';
  return [p.address, at].filter(Boolean).join(' · ');
}

/** What a place being edited holds, as the fields have it (text). */
export interface PlaceDraft {
  name: string;
  address: string;
  lat: string;
  lon: string;
}

export function draftOf(p: Place | null): PlaceDraft {
  return {
    name: p?.name ?? '',
    address: p?.address ?? '',
    lat: p?.lat !== undefined ? String(p.lat) : '',
    lon: p?.lon !== undefined ? String(p.lon) : '',
  };
}

const PLACE_NAME = /^[\p{L}\p{N}][\p{L}\p{N} _-]{0,31}$/u;

/** What is wrong with a draft, as profile.Place.Validate says it, or null; `others` are the names
    of the other places. */
export function draftProblem(d: PlaceDraft, others: readonly string[]): string | null {
  const name = d.name.trim();
  if (!PLACE_NAME.test(name)) return 'A name of 1 to 32 letters, digits, spaces, - or _.';
  if (others.some((o) => o.toLowerCase() === name.toLowerCase())) return `There is a place called ${name} already.`;
  if ([...d.address].length > 200) return 'An address of one line, at most 200 characters.';
  const hasLat = d.lat.trim() !== '';
  const hasLon = d.lon.trim() !== '';
  if (hasLat !== hasLon) return 'Both coordinates, or neither.';
  if (hasLat) {
    const lat = Number(d.lat);
    const lon = Number(d.lon);
    if (!Number.isFinite(lat) || lat < -90 || lat > 90) return 'Latitude is a number from -90 to 90.';
    if (!Number.isFinite(lon) || lon < -180 || lon > 180) return 'Longitude is a number from -180 to 180.';
  }
  if (!d.address.trim() && !hasLat) return 'An address, coordinates, or both.';
  return null;
}

/** The place a draft describes. */
export function placeOf(d: PlaceDraft): Place {
  const p: Place = { name: d.name.trim() };
  if (d.address.trim()) p.address = d.address.trim();
  if (d.lat.trim() !== '' && d.lon.trim() !== '') {
    p.lat = Number(d.lat);
    p.lon = Number(d.lon);
  }
  return p;
}

/** The profile with one place put in where `was` stood (or added), or removed (`p` null). */
export function withPlace(profile: Profile, was: string | null, p: Place | null): Profile {
  const places = profile.places.filter((x) => x.name !== was);
  const at = was === null ? places.length : profile.places.findIndex((x) => x.name === was);
  if (p) places.splice(Math.max(0, at), 0, p);
  return { ...profile, places };
}

/** What a missing field is called in the sentence that asks for it. */
const MISSING_WORDS: Record<string, string> = {
  'places.home': 'a place called home',
  language: 'a language',
  units: 'units',
  timeZone: 'a time zone',
};

export function missingWords(missing: readonly string[]): string {
  const words = missing.map((m) => MISSING_WORDS[m] ?? m);
  if (words.length <= 1) return words.join('');
  return `${words.slice(0, -1).join(', ')} and ${words[words.length - 1]}`;
}

/** The language tags the selector offers; the profile's own is added when it is none of them. */
export const LANGUAGES: readonly { tag: string; label: string }[] = [
  { tag: 'de-DE', label: 'Deutsch (Deutschland)' },
  { tag: 'de-AT', label: 'Deutsch (Österreich)' },
  { tag: 'de-CH', label: 'Deutsch (Schweiz)' },
  { tag: 'en-GB', label: 'English (UK)' },
  { tag: 'en-US', label: 'English (US)' },
  { tag: 'fr-FR', label: 'Français' },
  { tag: 'es-ES', label: 'Español' },
  { tag: 'it-IT', label: 'Italiano' },
  { tag: 'nl-NL', label: 'Nederlands' },
  { tag: 'pl-PL', label: 'Polski' },
];

/** The IANA zones this device knows, or a few when it cannot list them. */
export function timeZones(): string[] {
  const intl = Intl as unknown as { supportedValuesOf?: (k: string) => string[] };
  try {
    const all = intl.supportedValuesOf?.('timeZone');
    if (all?.length) return all;
  } catch {
    /* an older WebView */
  }
  return ['Europe/Berlin', 'Europe/Vienna', 'Europe/Zurich', 'Europe/London', 'America/New_York', 'UTC'];
}

/** What a profile field is called where a grant is set. */
export const FIELD_WORDS: Record<string, string> = {
  places: 'Places',
  language: 'Language',
  units: 'Units',
  timeZone: 'Time zone',
};
