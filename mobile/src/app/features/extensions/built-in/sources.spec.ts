import { describe, expect, it } from 'vitest';
import type { SecretSource, SourceProvider } from '../../../core/protocol/nocturn-protocol';
import { demoSourceProviders } from '../../../core/demo/data/settings';
import {
  defaultSourceName,
  removalNote,
  sourceCell,
  sourceReads,
  sourceSchema,
  sourceSub,
  syncEvery,
  validSourceName,
} from './sources';

const NOW = Date.UTC(2026, 10, 30, 12, 0, 0);
const VW: SourceProvider = demoSourceProviders()[0];

function source(over: Partial<SecretSource> = {}): SecretSource {
  return {
    name: 'bitwarden',
    type: 'bitwarden',
    settings: { url: 'https://vault.home.example:8443', collection: 'nocturn' },
    syncSeconds: 300,
    credentials: true,
    state: 'connected',
    lastSync: new Date(NOW - 3 * 60_000).toISOString(),
    items: 6,
    secrets: 7,
    ...over,
  };
}

describe('a secret source as a row', () => {
  it('lights its LED by state: allow, off hollow, danger, and ask while syncing', () => {
    expect(sourceCell(source())).toEqual({ state: 'allow', word: 'Connected', hollow: false });
    expect(sourceCell(source({ state: 'locked' }))).toEqual({ state: 'off', word: 'Locked', hollow: true });
    expect(sourceCell(source({ state: 'rejected' })).state).toBe('danger');
    expect(sourceCell(source({ state: 'error' })).word).toBe('Failed');
    expect(sourceCell(source({ syncing: true })).word).toBe('Syncing');
    expect(sourceCell(source(), true).state).toBe('ask');
  });

  it('says what it reads in its provider’s words, then its items and the last sync', () => {
    expect(sourceReads(source(), VW)).toBe('vault.home.example:8443 · collection nocturn');
    expect(sourceSub(source(), VW, NOW)).toBe(
      'vault.home.example:8443 · collection nocturn · 6 items · synced 3 min ago',
    );
    expect(sourceSub(source({ state: 'locked', lastSync: undefined }), VW, NOW)).toBe(
      'vault.home.example:8443 · collection nocturn',
    );
    // Without its provider's declaration, the values alone.
    expect(sourceReads(source(), undefined)).toBe('https://vault.home.example:8443 · nocturn');
  });

  it('says how often it syncs and what a removal takes', () => {
    expect(syncEvery(300)).toBe('every 5 min');
    expect(syncEvery(3600)).toBe('every 1 h');
    expect(syncEvery(45)).toBe('every 45 s');
    expect(removalNote(source(), 'Vaultwarden')).toContain('its 7 secrets leave the permission tree');
    expect(removalNote(source(), 'Vaultwarden')).toContain('The items stay in Vaultwarden; other sources keep theirs');
  });
});

describe('a secret source’s name', () => {
  const name = (url: string, collection: string) => defaultSourceName(VW, { url, collection });

  it('is offered from the settings the provider names, as the daemon makes it', () => {
    expect(name('https://vault.example.org', 'Home')).toBe('vault-home');
    expect(name('https://bitwarden.office.example/', 'Ops Team')).toBe('bitwarden-ops-team');
    expect(name('http://127.0.0.1:8080', 'nocturn')).toBe('127-0-0-1-nocturn');
    expect(name('https://home.example', 'home')).toBe('home');
    expect(name('https://vault.example', '')).toBe('source');
    expect(name('https://vault.example', 'c1f0e6a2-4b7d-4e8a-9f3c-2d5b6a7e8f90')).toBe(
      'vault-c1f0e6a2-4b7d-4e8a-9f3c-2d',
    );
  });

  it('takes what the daemon takes, and not the vault’s or the extensions’ group', () => {
    for (const ok of ['home', 'vault-home', 'bitwarden', '0ffice', 'a'.repeat(32)])
      expect(validSourceName(ok)).toBe(true);
    for (const no of ['', 'vault', 'ext', 'Home', 'home_vault', 'a/b', '-home', 'a'.repeat(33)]) {
      expect(validSourceName(no)).toBe(false);
    }
  });
});

describe('the form a source is drawn with', () => {
  it('is the provider’s settings in its order, then the source’s name and sync', () => {
    const s = sourceSchema(VW, { name: true });
    expect(s.order).toEqual(['url', 'collection', 'organization', 'name', 'sync']);
    expect(s.required).toEqual(['url', 'collection', 'name']);
    expect(s.properties['sync'].enum).toEqual(['1m', '5m', '15m', '1h']);
  });

  it('leaves the pinned settings out of an edit, and offers a source’s own interval', () => {
    const s = sourceSchema(VW, { name: true, syncSeconds: 120, fixed: ['url'] });
    expect(Object.keys(s.properties)).not.toContain('url');
    expect(s.properties['sync'].enum).toContain('2m');
    expect(s.properties['sync'].default).toBe('2m');
  });
});
