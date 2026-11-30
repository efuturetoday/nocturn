import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { beforeEach, describe, expect, it } from 'vitest';
import type { ClientCommand, SecretChoice, ServerEvent } from '../protocol/nocturn-protocol';
import { ConnectionService } from './connection.service';
import { fits, freeName, SecretService, suggestName } from './secret.service';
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

const ACME: SecretChoice = { alias: 'vault/acme', type: 'value', source: 'vault', destinations: ['mcp.acme.example'] };

let conn: ReturnType<typeof fakeConnection>;
let secrets: SecretService;

function setUp(url = 'ws://192.0.2.1:8080/ws'): void {
  conn = fakeConnection(url);
  TestBed.configureTestingModule({
    providers: [
      { provide: ConnectionService, useValue: conn },
      { provide: WorkspaceService, useValue: { active: signal('main') } },
    ],
  });
  secrets = TestBed.inject(SecretService);
  TestBed.tick();
}

describe('the secrets a consumer can be given', () => {
  beforeEach(() => setUp());

  it('asks for the list and takes it with whether this connection may carry a value', () => {
    expect(conn.sent).toEqual([{ cmd: 'secret.list', ws: 'main' }]);
    conn.deliver({ type: 'secret.list', ws: 'main', items: [ACME], private: false });
    expect(secrets.loaded()).toBe(true);
    expect(secrets.choices()).toEqual([ACME]);
    expect(secrets.private()).toBe(false);
  });

  it('binds by alias over any connection, and is done when the daemon says so', () => {
    conn.deliver({ type: 'secret.list', ws: 'main', items: [ACME], private: false });
    conn.sent.length = 0;
    secrets.bind('acme', 'vault/acme');
    expect(conn.sent).toEqual([{ cmd: 'secret.bind', ws: 'main', consumer: 'acme', alias: 'vault/acme' }]);
    conn.deliver({ type: 'secret.bound', ws: 'main', consumer: 'acme', alias: 'vault/acme' });
    expect(secrets.action()).toEqual({ kind: 'done', consumer: 'acme', alias: 'vault/acme' });
  });

  it('sends no value over a connection the daemon called not private', () => {
    conn.deliver({ type: 'secret.list', ws: 'main', items: [], private: false });
    conn.sent.length = 0;
    expect(secrets.create('acme', 'spec-token-value', ['mcp.acme.example'], 'acme')).toBe(false);
    expect(conn.sent).toEqual([]);
    expect(secrets.action().kind).toBe('refused');
  });

  it('sends a value once over a private one, and takes the refusal in the daemon’s words', () => {
    conn.deliver({ type: 'secret.list', ws: 'main', items: [], private: true });
    conn.sent.length = 0;
    expect(secrets.create('acme', 'spec-token-value', ['mcp.acme.example'], 'acme')).toBe(true);
    expect(conn.sent).toEqual([
      {
        cmd: 'secret.create',
        ws: 'main',
        name: 'acme',
        value: 'spec-token-value',
        hosts: ['mcp.acme.example'],
        bind: 'acme',
      },
    ]);
    conn.deliver({
      type: 'error',
      text: 'secret.create: a secret vault/acme exists already: choose it, or pick another name',
    });
    expect(secrets.action()).toEqual({
      kind: 'refused',
      why: 'a secret vault/acme exists already: choose it, or pick another name',
    });
  });
});

describe('the secrets in demo mode', () => {
  beforeEach(() => setUp('ws://demo:8765/ws'));

  it('makes none, and sends nothing', () => {
    conn.deliver({ type: 'secret.list', ws: 'main', items: [], private: true });
    conn.sent.length = 0;
    expect(secrets.create('acme', 'v', ['mcp.acme.example'])).toBe(false);
    expect(conn.sent).toEqual([]);
  });
});

describe('choosing', () => {
  it('fits a secret that may go to every host the consumer sends it to', () => {
    expect(fits(ACME, ['mcp.acme.example'])).toBe(true);
    expect(fits(ACME, ['MCP.ACME.example'])).toBe(true);
    expect(fits(ACME, ['other.example'])).toBe(false);
    expect(fits(ACME, [])).toBe(false);
  });

  it('suggests a name the vault takes', () => {
    expect(suggestName('Fuel Prices/apikey')).toBe('fuel-prices-apikey');
    expect(suggestName('')).toBe('secret');
  });

  it('names a new entry after its consumer, never one the vault holds', () => {
    expect(freeName('portainer', [ACME])).toBe('portainer');
    const taken = ['vault/portainer', 'vault/portainer-2'].map((alias) => ({ ...ACME, alias }));
    expect(freeName('portainer', taken)).toBe('portainer-3');
    expect(freeName('portainer', [{ ...ACME, alias: 'portainer' }])).toBe('portainer');
  });
});
