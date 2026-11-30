import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { beforeEach, describe, expect, it } from 'vitest';
import type { ClientCommand, ServerEvent } from '../protocol/nocturn-protocol';
import { ApprovalService } from './approval.service';
import { ChatService } from './chat.service';
import { ConnectionService } from './connection.service';
import { WorkspaceService } from './workspace.service';

/** A connection the test speaks for: it delivers events and records what the app sends. */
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

const ID = 'c0ffee';
let conn: ReturnType<typeof fakeConnection>;
let chat: ChatService;

beforeEach(() => {
  conn = fakeConnection();
  TestBed.configureTestingModule({
    providers: [
      { provide: ConnectionService, useValue: conn },
      { provide: WorkspaceService, useValue: { active: signal('main'), workspaces: signal([{ name: 'main' }]) } },
      { provide: ApprovalService, useValue: { frames: signal(new Set<number>()), framesIn: () => new Set<number>() } },
    ],
  });
  chat = TestBed.inject(ChatService);
  chat.openChat(ID);
  // A chat whose last turn failed after it had begun to answer.
  conn.deliver({
    type: 'chat.snapshot',
    id: ID,
    messages: [{ role: 'user', content: 'what is it?' }],
    tools: [[]],
  });
  conn.deliver({ type: 'chat.turnStart', chatId: ID, frame: 0 });
  conn.deliver({ type: 'chat.token', chatId: ID, frame: 0, text: 'It is a' });
  conn.deliver({ type: 'chat.turnEnd', chatId: ID, frame: 0, err: 'HTTP 404', tokens: 0 });
  conn.sent.length = 0;
});

describe('RETRY of a failed turn', () => {
  it('asks the daemon to run the turn again and adds no second bubble of the message', () => {
    chat.retry();

    expect(conn.sent).toEqual([{ cmd: 'chat.retry', ws: 'main', kind: 'user', id: ID }]);
    expect(chat.messages().map((m) => [m.role, m.content])).toEqual([['user', 'what is it?']]);
    expect(chat.running()).toBe(true);

    conn.deliver({ type: 'chat.retried', chatId: ID });
    conn.deliver({ type: 'chat.turnStart', chatId: ID, frame: 0 });
    conn.deliver({ type: 'chat.token', chatId: ID, frame: 0, text: 'A cat.' });
    conn.deliver({ type: 'chat.turnEnd', chatId: ID, frame: 0, tokens: 3 });
    expect(chat.messages().map((m) => [m.role, m.content])).toEqual([
      ['user', 'what is it?'],
      ['assistant', 'A cat.'],
    ]);
    expect(chat.running()).toBe(false);
  });

  it('keeps a refused retry a retry: the failed turn still stands on the daemon', () => {
    chat.retry();
    conn.deliver({ type: 'error', text: 'chat.retry: model "text" cannot see pictures' });
    expect(chat.running()).toBe(false);
    expect(chat.refusal()).toContain('cannot see');
    expect(chat.refusedRetry()).toBe(true);
  });

  it('sends a message refused before it reached the chat again, without a second bubble', () => {
    chat.submit('and this?');
    conn.deliver({ type: 'error', text: 'model "text" cannot see pictures' });
    expect(chat.refusedRetry()).toBe(false);
    conn.sent.length = 0;

    chat.resend('and this?');
    expect(conn.sent).toEqual([{ cmd: 'chat.submit', ws: 'main', kind: 'user', text: 'and this?', id: ID }]);
    expect(chat.messages().filter((m) => m.content === 'and this?')).toHaveLength(1);
    expect(chat.refusal()).toBeUndefined();
  });
});
