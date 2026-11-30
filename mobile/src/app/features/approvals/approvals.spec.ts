import { CUSTOM_ELEMENTS_SCHEMA, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { ApprovalRequest, ClientCommand, ServerEvent } from '../../core/protocol/nocturn-protocol';
import { ApprovalService } from '../../core/services/approval.service';
import { ChatListService } from '../../core/services/chat-list.service';
import { ConnectionService } from '../../core/services/connection.service';
import { KeyboardService } from '../../core/services/keyboard.service';
import { McpService } from '../../core/services/mcp.service';
import { VoiceService } from '../voice/voice.service';
import { ApprovalSheet } from './approval-sheet';
import { ApprovalsComponent } from './approvals';

/** A connection the test speaks for: it delivers events and records what the app sends. */
function fakeConnection() {
  const listeners: ((e: ServerEvent) => void)[] = [];
  const sent: ClientCommand[] = [];
  return {
    sent,
    connected: signal(true),
    currentUrl: signal('ws://homelab:8765/ws'),
    onEvent: (fn: (e: ServerEvent) => void) => {
      listeners.push(fn);
      return () => undefined;
    },
    send: (c: ClientCommand) => sent.push(c),
    deliver: (e: ServerEvent) => listeners.forEach((l) => l(e)),
  };
}

function ask(id: string, more: Partial<ApprovalRequest> = {}): ApprovalRequest {
  return {
    type: 'approval.request',
    id,
    kind: 'net',
    target: 'api.github.com',
    tool: 'http_write',
    expiresAt: '2026-11-29T10:00:00Z',
    options: [{ id: 'once', recall: 'never' }],
    ...more,
  };
}

let conn: ReturnType<typeof fakeConnection>;
const voice = { active: signal(false), ask: signal<{ id: string } | null>(null) };

beforeEach(() => {
  conn = fakeConnection();
  voice.active.set(false);
  voice.ask.set(null);
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: ConnectionService, useValue: conn },
      { provide: VoiceService, useValue: voice },
      { provide: ChatListService, useValue: { chats: signal([{ id: 'c1', name: 'Install Immich', source: 'user' }]) } },
      { provide: McpService, useValue: { servers: signal([]) } },
      { provide: KeyboardService, useValue: { dismiss: vi.fn() } },
    ],
  });
});

describe('ApprovalService', () => {
  it('keeps every question with what the sheet shows, once per id', () => {
    const s = TestBed.inject(ApprovalService);
    conn.deliver(ask('a1', { holder: 'chat:c1', secret: 'gh', args: 'x=1', locked: true }));
    conn.deliver(ask('a1'));
    expect(s.pending()).toHaveLength(1);
    expect(s.pending()[0]).toMatchObject({ holder: 'chat:c1', secret: 'gh', args: 'x=1', locked: true });
  });

  it('Later frees the sheet; the questions keep waiting, and a new one opens it again', () => {
    const s = TestBed.inject(ApprovalService);
    conn.deliver(ask('a1'));
    conn.deliver(ask('a2'));
    s.later();
    expect(s.queue()).toEqual([]);
    expect(s.pending().map((p) => p.id)).toEqual(['a1', 'a2']);
    conn.deliver(ask('a3'));
    expect(s.queue().map((p) => p.id)).toEqual(['a3']);
  });

  it('a question shown again waits aside; only one asked now opens the sheet', () => {
    const s = TestBed.inject(ApprovalService);
    conn.deliver(ask('a1', { again: true }));
    conn.deliver(ask('a2', { again: true }));
    expect(s.queue()).toEqual([]);
    expect(s.pending().map((p) => p.id)).toEqual(['a1', 'a2']);
    conn.deliver(ask('a3'));
    expect(s.queue().map((p) => p.id)).toEqual(['a3']);
    expect(s.review('a1')).toBe(true);
    expect(s.focus()).toBe('a1');
  });

  it('review brings the sheet back at one question, with the others behind it', () => {
    const s = TestBed.inject(ApprovalService);
    conn.deliver(ask('a1'));
    conn.deliver(ask('a2'));
    s.later();
    expect(s.review('a2')).toBe(true);
    expect(s.focus()).toBe('a2');
    expect(s.queue().map((p) => p.id)).toEqual(['a1', 'a2']);
  });

  it('a chat brings back its own questions only', () => {
    const s = TestBed.inject(ApprovalService);
    conn.deliver(ask('a1', { chatId: 'c1', holder: 'chat:c1' }));
    conn.deliver(ask('a2', { holder: 'agent:backup' }));
    s.later();
    expect(s.reviewChat('c1')).toBe(true);
    expect(s.queue().map((p) => p.id)).toEqual(['a1']);
    expect(s.reviewChat('zz')).toBe(false);
  });

  it('answers with the option chosen and remembers who answered', () => {
    const s = TestBed.inject(ApprovalService);
    conn.deliver(ask('a1'));
    conn.deliver(ask('a2'));
    s.resolve('a1', 'once');
    expect(conn.sent).toEqual([{ cmd: 'approval.resolve', id: 'a1', option: 'once' }]);
    conn.deliver({ type: 'approval.resolved', id: 'a1' });
    conn.deliver({ type: 'approval.resolved', id: 'a2' });
    expect(s.pending()).toEqual([]);
    expect(s.closedElsewhere().map((c) => c.ask.id)).toEqual(['a2']);
  });
});

describe('the approval sheet over the app', () => {
  function render() {
    TestBed.overrideComponent(ApprovalsComponent, {
      set: { imports: [ApprovalSheet], schemas: [CUSTOM_ELEMENTS_SCHEMA] },
    });
    const f = TestBed.createComponent(ApprovalsComponent);
    f.detectChanges();
    const c = f.componentInstance as unknown as {
      open(): boolean;
      visible(): { id: string }[];
      current(): { id: string }[];
      index(): number;
      canDismiss(): Promise<boolean>;
      answer(a: { id: string }, option: string): void;
      page(step: -1 | 1): void;
    };
    return { f, c, s: TestBed.inject(ApprovalService) };
  }

  it('is up while a question waits, and cannot be swiped away while one does', async () => {
    const { c, s } = render();
    expect(c.open()).toBe(false);
    conn.deliver(ask('a1'));
    expect(c.open()).toBe(true);
    expect(await c.canDismiss()).toBe(false);
    s.later();
    expect(c.open()).toBe(false);
    expect(await c.canDismiss()).toBe(true);
    expect(s.pending()).toHaveLength(1);
  });

  it('answers two questions one after the other', () => {
    const { c } = render();
    conn.deliver(ask('a1'));
    conn.deliver(ask('a2'));
    expect(c.current()[0].id).toBe('a1');
    expect(c.index()).toBe(1);
    c.answer(c.current()[0], 'once');
    expect(c.current()[0].id).toBe('a2');
    expect(c.visible()).toHaveLength(1);
    c.answer(c.current()[0], 'deny');
    expect(c.open()).toBe(false);
    expect(conn.sent.map((x) => (x as { id: string }).id)).toEqual(['a1', 'a2']);
  });

  it('pages through what waits, and stops at either end', () => {
    const { c, s } = render();
    conn.deliver(ask('a1'));
    conn.deliver(ask('a2'));
    c.page(1);
    expect(c.current()[0].id).toBe('a2');
    expect(c.index()).toBe(2);
    c.page(1);
    expect(c.current()[0].id).toBe('a2');
    c.page(-1);
    expect(c.current()[0].id).toBe('a1');
    s.show('nope');
    expect(c.current()[0].id).toBe('a1');
  });

  it('a question answered on another device closes here', () => {
    const { c } = render();
    conn.deliver(ask('a1'));
    conn.deliver({ type: 'approval.resolved', id: 'a1' });
    expect(c.open()).toBe(false);
    expect(TestBed.inject(ApprovalService).closedElsewhere()).toHaveLength(1);
  });

  it('leaves the voice its own question while the voice screen asks it', () => {
    const { c } = render();
    conn.deliver(ask('v1', { holder: 'voice' }));
    voice.ask.set({ id: 'v1' });
    voice.active.set(true);
    expect(c.open()).toBe(false);
    voice.active.set(false);
    expect(c.open()).toBe(true);
  });

  it('answering a question that already closed sends nothing', () => {
    const { c } = render();
    conn.deliver(ask('a1'));
    const a = c.current()[0];
    conn.deliver({ type: 'approval.resolved', id: 'a1' });
    c.answer(a, 'once');
    expect(conn.sent).toEqual([]);
  });
});
