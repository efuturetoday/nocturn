import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { beforeEach, describe, expect, it } from 'vitest';
import type { ClientCommand, ServerEvent } from '../protocol/nocturn-protocol';
import { ConnectionService } from './connection.service';
import { SshHostService } from './ssh-host.service';
import { WorkspaceService } from './workspace.service';

function fakeConnection() {
  const listeners: ((e: ServerEvent) => void)[] = [];
  const sent: ClientCommand[] = [];
  return {
    sent,
    state: signal('connected'),
    onEvent: (fn: (e: ServerEvent) => void) => {
      listeners.push(fn);
      return () => undefined;
    },
    send: (c: ClientCommand) => sent.push(c),
    deliver: (e: ServerEvent) => listeners.forEach((l) => l(e)),
  };
}

let conn: ReturnType<typeof fakeConnection>;
let hosts: SshHostService;

beforeEach(() => {
  conn = fakeConnection();
  TestBed.configureTestingModule({
    providers: [
      { provide: ConnectionService, useValue: conn },
      { provide: WorkspaceService, useValue: { active: signal('main') } },
    ],
  });
  hosts = TestBed.inject(SshHostService);
  TestBed.tick();
  conn.sent.length = 0;
});

describe('the trusted SSH host keys', () => {
  it('asks for the list again once a host-key question is answered', () => {
    conn.deliver({ type: 'approval.request', id: 'a1', ws: 'main', kind: 'ssh.hostkey', target: 'fw' } as ServerEvent);
    conn.deliver({ type: 'approval.request', id: 'a2', ws: 'main', kind: 'net', target: 'x' } as ServerEvent);
    conn.deliver({ type: 'approval.resolved', id: 'a2' });
    expect(conn.sent).toEqual([]);
    conn.deliver({ type: 'approval.resolved', id: 'a1' });
    expect(conn.sent).toEqual([{ cmd: 'sshhost.list', ws: 'main' }]);
  });

  it('keeps a refused removal as an error, until the next try or list', () => {
    hosts.forget('fw');
    conn.deliver({ type: 'error', text: 'sshhost.forget: no such host' });
    expect(hosts.error()).toBe('no such host');
    hosts.forget('fw');
    expect(hosts.error()).toBeNull();
  });
});
