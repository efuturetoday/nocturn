import type { FormSchema, SecretSource, SourceProvider } from '../../../core/protocol/nocturn-protocol';
import type { Choice, Signal } from '../../../shared/ui';
import { relativeTime } from '../../../shared/time/words';

/**
 * How a secret source reads on its provider's page, whatever its provider: every word here comes from
 * the provider's declaration (`SourceProvider`: its title, its settings form, the settings a name is
 * made of), so a new provider needs no line of this file.
 */

/** How a source's state reads in its LED cell: the colour says the state, the word names it. */
export interface SourceCell {
  state: Signal;
  word: string;
  /** Drawn hollow: nothing is wrong, nothing is set either (not unlocked yet). */
  hollow: boolean;
}

/** The LED cell of a source: syncing waits (ask), connected is allow, locked is off, a refusal or a
    failure is danger. */
export function sourceCell(s: Pick<SecretSource, 'state' | 'syncing'>, busy = false): SourceCell {
  if (s.syncing || busy) return { state: 'ask', word: 'Syncing', hollow: false };
  switch (s.state) {
    case 'connected':
      return { state: 'allow', word: 'Connected', hollow: false };
    case 'rejected':
      return { state: 'danger', word: 'Rejected', hollow: false };
    case 'error':
      return { state: 'danger', word: 'Failed', hollow: false };
    default:
      return { state: 'off', word: 'Locked', hollow: true };
  }
}

/** A source's name as the daemon takes it: lower-case letters, digits and '-', at most 32, and not
    the vault's or the extensions' group. */
export function validSourceName(name: string): boolean {
  return /^[a-z0-9][a-z0-9-]{0,31}$/.test(name) && name !== 'vault' && name !== 'ext';
}

/** Lower-case letters and digits, a hyphen between words: how the daemon slugs a name. */
function slug(text: string): string {
  const words = text.toLowerCase().match(/[a-z0-9]+/g) ?? [];
  const s = words.join('-');
  return s.length > 48 ? s.slice(0, 48).replace(/-+$/, '') : s || 'item';
}

/** A URL's host's first label, or the whole host when it is an address. */
function hostLabel(url: string): string {
  let host = url;
  try {
    host = new URL(url).hostname || url;
  } catch {
    // Not a URL yet: name it by what was typed.
  }
  const ip = /^\d+(\.\d+){3}$/.test(host) || host.startsWith('[');
  return ip ? host : host.split('.')[0];
}

/** Whether a setting of the provider holds a URL. */
function isUri(p: SourceProvider, key: string): boolean {
  return p.settings.properties[key]?.format === 'uri';
}

/** The name a new source is offered, as the daemon makes it (`DefaultSourceName`): the settings the
    provider names (`nameFrom`), a URL by its host's first label, `vault-home` for a Vaultwarden at
    https://vault.example.org and its collection Home. */
export function defaultSourceName(p: SourceProvider, settings: Readonly<Record<string, string>>): string {
  let name = '';
  for (const key of p.nameFrom ?? []) {
    let v = (settings[key] ?? '').trim();
    if (!v) continue;
    if (isUri(p, key)) v = hostLabel(v);
    const part = slug(v);
    if (part !== name) name = name ? `${name}-${part}` : part;
  }
  if (name.length > 32) name = name.slice(0, 32).replace(/-+$/, '');
  return validSourceName(name) ? name : 'source';
}

/** A URL setting as a row says it: its host. */
function hostOf(url: string): string {
  try {
    return new URL(url).host || url;
  } catch {
    return url;
  }
}

/** What a source reads, in a few words: the settings its name is made of, a URL by its host, any
    other with its title before it (`vault.home.example · collection nocturn`). */
export function sourceReads(s: SecretSource, p: SourceProvider | undefined): string {
  const keys = p?.nameFrom?.length ? p.nameFrom : Object.keys(s.settings ?? {});
  return keys
    .filter((k) => s.settings?.[k])
    .map((k) => {
      const v = s.settings[k];
      if (p && isUri(p, k)) return hostOf(v);
      const title = p?.settings.properties[k]?.title;
      return title ? `${title.toLowerCase()} ${v}` : v;
    })
    .join(' · ');
}

/** "3 min ago", "just now", "never": when it was last synced. */
export function lastSynced(s: Pick<SecretSource, 'lastSync'>, now: number): string {
  const r = relativeTime(s.lastSync, now);
  if (r === 'never') return 'never';
  return r === 'now' ? 'just now' : `${r} ago`;
}

/** "every 5 min": how often it syncs. */
export function syncEvery(seconds: number): string {
  if (seconds % 3600 === 0) return `every ${seconds / 3600} h`;
  if (seconds % 60 === 0) return `every ${seconds / 60} min`;
  return `every ${seconds} s`;
}

/** A row's sub-line: what it reads, then how many items and when it last synced. */
export function sourceSub(s: SecretSource, p: SourceProvider | undefined, now: number): string {
  const parts = [sourceReads(s, p)].filter(Boolean);
  if (s.state === 'connected' || s.lastSync) {
    parts.push(`${s.items} ${s.items === 1 ? 'item' : 'items'}`, `synced ${lastSynced(s, now)}`);
  }
  return parts.join(' · ');
}

/** What becomes of a source's items when it is removed, said before Remove is pressed. */
export function removalNote(s: SecretSource, title: string): string {
  const n = s.secrets;
  const items = n === 1 ? 'its 1 secret leaves' : n ? `its ${n} secrets leave` : 'its secrets leave';
  return `nocturn forgets its credentials, ${items} the permission tree, and every rule on them goes too. The items stay in ${title}; other sources keep theirs.`;
}

/** How often a source is synced, as the daemon takes a duration. */
export const SYNC_CHOICES: readonly Choice[] = [
  { value: '1m', label: '1 min' },
  { value: '5m', label: '5 min' },
  { value: '15m', label: '15 min' },
  { value: '1h', label: '1 h' },
];

/** A whole number of seconds as the choices write it: "5m", "1h", or seconds. */
export function syncDuration(seconds: number): string {
  if (seconds % 3600 === 0) return `${seconds / 3600}h`;
  if (seconds % 60 === 0) return `${seconds / 60}m`;
  return `${seconds}s`;
}

/** The sync durations offered, with a source's own interval among them when the terminal set one they
    lack. */
export function syncValues(seconds?: number): string[] {
  const values = SYNC_CHOICES.map((c) => c.value);
  if (seconds === undefined) return values;
  const own = syncDuration(seconds);
  return values.includes(own) ? values : [...values, own];
}

/**
 * The form a source is added or edited with, as the shared form draws it: the provider's settings,
 * then the source's own name and sync, which every source has. `fixed` settings are left out (shown
 * beside the form, not edited: the ones the credentials were issued for, on an edit).
 */
export function sourceSchema(
  p: SourceProvider,
  opts: { name: boolean; syncSeconds?: number; fixed?: readonly string[] },
): FormSchema {
  const fixed = new Set(opts.fixed ?? []);
  const properties: FormSchema['properties'] = {};
  for (const [k, v] of Object.entries(p.settings.properties)) if (!fixed.has(k)) properties[k] = v;
  const order = (p.settings.order ?? []).filter((k) => !fixed.has(k));
  const required = (p.settings.required ?? []).filter((k) => !fixed.has(k));
  if (opts.name) {
    properties['name'] = {
      type: 'string',
      title: 'Name',
      description: 'How this workspace calls the source. Lower-case letters, digits and hyphens.',
      maxLength: 32,
    };
    required.push('name');
  }
  properties['sync'] = {
    type: 'string',
    title: 'Sync',
    enum: syncValues(opts.syncSeconds),
    default: opts.syncSeconds ? syncDuration(opts.syncSeconds) : '5m',
  };
  return {
    type: 'object',
    properties,
    required,
    order: [...order, ...Object.keys(properties).filter((k) => !order.includes(k))],
  };
}
