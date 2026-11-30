import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { beforeEach, describe, expect, it } from 'vitest';
import type { ClientCommand, SecretSource, ServerEvent } from '../protocol/nocturn-protocol';
import { ConnectionService } from './connection.service';
import { SecretSourceService } from './secret-source.service';
import { WorkspaceService } from './workspace.service';

function fakeConnection(url: string) {
  const listeners: ((e: ServerEvent) => void)[] = [];
  const sent: ClientCommand[] = [];
  return {
    sent,
    state: signal('connected'),
    currentUrl: signal<string | null>(url),
    onEvent: (fn: (e: ServerEvent) => void) => {
      listeners.push(fn);
      return () => undefined;
    },
    send: (c: ClientCommand) => sent.push(c),
    deliver: (e: ServerEvent) => listeners.forEach((l) => l(e)),
  };
}

const SOURCE: SecretSource = {
  name: 'bitwarden',
  type: 'bitwarden',
  settings: { url: 'https://vault.example', collection: 'nocturn' },
  syncSeconds: 300,
  credentials: true,
  state: 'connected',
  items: 3,
  secrets: 3,
};

const FORM = {
  type: 'bitwarden',
  name: 'bitwarden',
  settings: { url: 'https://vault.example', collection: 'nocturn' },
  credentials: { client_id: 'user.1', client_secret: 'cs', email: 'e@x', master_password: 'spec-master-pw' },
};

let conn: ReturnType<typeof fakeConnection>;
let sources: SecretSourceService;

function setUp(url = 'ws://192.0.2.1:8080/ws'): void {
  conn = fakeConnection(url);
  TestBed.configureTestingModule({
    providers: [
      { provide: ConnectionService, useValue: conn },
      { provide: WorkspaceService, useValue: { active: signal('main') } },
    ],
  });
  sources = TestBed.inject(SecretSourceService);
  TestBed.tick();
}

describe('the secret sources', () => {
  beforeEach(() => setUp());

  it('asks for the list and the providers, and takes the list with whether this connection may add one', () => {
    expect(conn.sent).toEqual([{ cmd: 'secretsource.list', ws: 'main' }, { cmd: 'secretsource.providers' }]);
    conn.deliver({ type: 'secretsource.list', ws: 'main', items: [SOURCE], private: true });
    expect(sources.loaded()).toBe(true);
    expect(sources.sources()).toEqual([SOURCE]);
    expect(sources.private()).toBe(true);
  });

  it('sends no credentials over a connection the daemon called not private', () => {
    conn.deliver({ type: 'secretsource.list', ws: 'main', items: [], private: false });
    conn.sent.length = 0;
    sources.addSource(FORM);
    expect(conn.sent).toEqual([]);
    expect(sources.add().kind).toBe('refused');
  });

  it('sends the add once, by name, and counts it added when the list names it', () => {
    conn.deliver({ type: 'secretsource.list', ws: 'main', items: [], private: true });
    conn.sent.length = 0;
    sources.addSource(FORM);
    expect(conn.sent).toEqual([
      {
        cmd: 'secretsource.add',
        ws: 'main',
        sourceType: 'bitwarden',
        name: 'bitwarden',
        replace: undefined,
        settings: FORM.settings,
        sync: undefined,
        credentials: FORM.credentials,
      },
    ]);
    expect(sources.add().kind).toBe('sending');
    expect(JSON.stringify(sources.add())).not.toContain('spec-master-pw');
    conn.deliver({ type: 'secretsource.list', ws: 'main', items: [SOURCE], private: true });
    expect(sources.add().kind).toBe('added');
  });

  it('waits for the list to name the source it added, and sends a replace with its flag', () => {
    const office = { ...SOURCE, name: 'office', settings: { url: 'https://vault.office.example', collection: 'ops' } };
    conn.deliver({ type: 'secretsource.list', ws: 'main', items: [SOURCE], private: true });
    conn.sent.length = 0;
    sources.addSource({ ...FORM, name: 'office' });
    expect(conn.sent.at(-1)).toMatchObject({ cmd: 'secretsource.add', name: 'office', replace: undefined });
    conn.deliver({ type: 'secretsource.list', ws: 'main', items: [SOURCE], private: true });
    expect(sources.add().kind).toBe('sending');
    conn.deliver({ type: 'secretsource.list', ws: 'main', items: [SOURCE, office], private: true });
    expect(sources.add().kind).toBe('added');

    sources.resetAdd();
    sources.addSource({ ...FORM, name: 'office', replace: true });
    expect(conn.sent.at(-1)).toMatchObject({ cmd: 'secretsource.add', name: 'office', replace: true });
  });

  it('sends an edit without credentials over any connection, and keeps its refusal', () => {
    conn.deliver({ type: 'secretsource.list', ws: 'main', items: [SOURCE], private: false });
    conn.sent.length = 0;
    sources.updateSource('bitwarden', { newName: 'vault-home', sync: '15m' });
    expect(conn.sent).toEqual([
      { cmd: 'secretsource.update', ws: 'main', name: 'bitwarden', newName: 'vault-home', sync: '15m' },
    ]);
    expect(sources.update()).toEqual({ kind: 'sending', name: 'vault-home' });
    conn.deliver({ type: 'secretsource.list', ws: 'main', items: [{ ...SOURCE, name: 'vault-home' }], private: false });
    expect(sources.update().kind).toBe('added');

    sources.updateSource('vault-home', { settings: { collection: 'x' } });
    conn.deliver({ type: 'error', text: 'secretsource.update: a collection is required' });
    expect(sources.update()).toEqual({ kind: 'refused', why: 'a collection is required' });
    expect(sources.error()).toBeNull();
  });

  it('keeps a refused add as its own outcome and a refused removal as an error', () => {
    conn.deliver({ type: 'secretsource.list', ws: 'main', items: [], private: true });
    sources.addSource(FORM);
    conn.deliver({ type: 'error', text: 'secretsource.add: source "bitwarden": sync "x": bad' });
    expect(sources.add()).toEqual({ kind: 'refused', why: 'source "bitwarden": sync "x": bad' });
    sources.remove('bitwarden');
    expect(sources.busy().has('bitwarden')).toBe(true);
    conn.deliver({ type: 'error', text: 'secretsource.remove: could not remove it: disk full' });
    expect(sources.error()).toBe('could not remove it: disk full');
    expect(sources.busy().size).toBe(0);
  });

  it('is busy with a sync until a list shows the source no longer syncing', () => {
    sources.sync('bitwarden');
    expect(conn.sent.at(-1)).toEqual({ cmd: 'secretsource.sync', ws: 'main', name: 'bitwarden' });
    conn.deliver({ type: 'secretsource.list', ws: 'main', items: [{ ...SOURCE, syncing: true }], private: true });
    expect(sources.busy().has('bitwarden')).toBe(true);
    conn.deliver({ type: 'secretsource.list', ws: 'main', items: [SOURCE], private: true });
    expect(sources.busy().size).toBe(0);
  });
});

describe('the secret sources in demo mode', () => {
  beforeEach(() => setUp('ws://demo/ws'));

  it('sends nothing on add, even where the demo calls the connection private', () => {
    conn.deliver({ type: 'secretsource.list', ws: 'main', items: [SOURCE], private: true });
    conn.sent.length = 0;
    sources.addSource(FORM);
    expect(conn.sent).toEqual([]);
    expect(sources.add().kind).toBe('refused');
  });
});

describe('the providers', () => {
  beforeEach(() => setUp());

  it('takes the providers the daemon names, whatever the workspace', () => {
    conn.deliver({
      type: 'secretsource.providers',
      items: [
        {
          type: 'bitwarden',
          title: 'Vaultwarden',
          settings: { type: 'object', properties: { url: { type: 'string', format: 'uri' } } },
          credentials: { type: 'object', properties: { email: { type: 'string' } }, required: ['email'] },
        },
      ],
    });
    expect(sources.provider('bitwarden')?.title).toBe('Vaultwarden');
    expect(sources.provider('other')).toBeUndefined();
  });
});
