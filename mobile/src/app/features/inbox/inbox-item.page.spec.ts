import { CUSTOM_ELEMENTS_SCHEMA, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { NavController } from '@ionic/angular/standalone';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ClientCommand, InboxEntry, ServerEvent } from '../../core/protocol/nocturn-protocol';
import { ApprovalService } from '../../core/services/approval.service';
import { ConnectionService } from '../../core/services/connection.service';
import { NotificationService } from '../../core/services/notification.service';
import { InboxItemPage } from './inbox-item.page';

function fakeConnection() {
  const listeners: ((e: ServerEvent) => void)[] = [];
  return {
    connected: signal(false),
    currentUrl: signal<string | null>('ws://homelab:8765/ws'),
    onEvent: (fn: (e: ServerEvent) => void) => {
      listeners.push(fn);
      return () => undefined;
    },
    send: (_: ClientCommand) => undefined,
    deliver: (e: ServerEvent) => listeners.forEach((l) => l(e)),
  };
}

const ASK: ServerEvent = {
  type: 'approval.request',
  id: 'a2',
  holder: 'agent:backup',
  tool: 'file_write',
  kind: 'file',
  target: '/mnt/nas/backups',
  expiresAt: '2026-11-29T10:00:00Z',
  options: [{ id: 'once', recall: 'never' }],
};

describe('landing from a push', () => {
  let conn: ReturnType<typeof fakeConnection>;
  let nav: { navigateRoot: ReturnType<typeof vi.fn> };
  const items = signal<InboxEntry[] | null>(null);

  beforeEach(() => {
    vi.useFakeTimers();
    conn = fakeConnection();
    nav = { navigateRoot: vi.fn(async () => true) };
    items.set(null);
    TestBed.configureTestingModule({
      providers: [
        { provide: ConnectionService, useValue: conn },
        { provide: NotificationService, useValue: { items } },
        { provide: NavController, useValue: nav },
      ],
    });
    TestBed.overrideComponent(InboxItemPage, { set: { imports: [], schemas: [CUSTOM_ELEMENTS_SCHEMA] } });
  });
  afterEach(() => vi.useRealTimers());

  function render(id: string, q?: string) {
    const f = TestBed.createComponent(InboxItemPage);
    f.componentRef.setInput('id', id);
    if (q) f.componentRef.setInput('q', q);
    f.detectChanges();
    const text = () => (f.nativeElement as HTMLElement).textContent!.replace(/\s+/g, ' ');
    return { f, text, approvals: TestBed.inject(ApprovalService) };
  }

  it('on a cold start: says it is connecting with the push text, then opens that question', () => {
    const { f, text, approvals } = render('a2', 'backup (agent) wants to write to /mnt/nas/backups.');
    expect(text()).toContain('Connecting to homelab…');
    expect(text()).toContain('backup (agent) wants to write to /mnt/nas/backups.');
    expect(nav.navigateRoot).not.toHaveBeenCalled();

    conn.connected.set(true);
    f.detectChanges();
    expect(text()).toContain('Fetching the question…');

    conn.deliver(ASK);
    f.detectChanges();
    expect(approvals.focus()).toBe('a2');
    expect(approvals.queue().map((a) => a.id)).toEqual(['a2']);
    expect(nav.navigateRoot).toHaveBeenCalledWith('/app/inbox', expect.objectContaining({ replaceUrl: true }));
  });

  it('opens the same question by its inbox item id', () => {
    conn.connected.set(true);
    const { f, approvals } = render('waiting:a2');
    conn.deliver(ASK);
    items.set([
      { id: 'waiting:a2', kind: 'approval', read: false, waiting: true, detail: { approvalId: 'a2', kind: 'file' } },
    ]);
    f.detectChanges();
    expect(approvals.focus()).toBe('a2');
  });

  it('a push that names no question opens the newest', () => {
    conn.connected.set(true);
    const { f, approvals } = render('waiting');
    conn.deliver({ ...ASK, id: 'a1' } as ServerEvent);
    conn.deliver(ASK);
    f.detectChanges();
    expect(approvals.focus()).toBe('a2');
  });

  it('a question no longer waiting says so once every open one has been presented', () => {
    conn.connected.set(true);
    const { f, text } = render('gone1');
    expect(text()).toContain('Fetching the question…');
    vi.advanceTimersByTime(3000);
    f.detectChanges();
    expect(text()).toContain('Open the inbox');
    expect(text()).not.toContain('Fetching');
    expect(nav.navigateRoot).not.toHaveBeenCalled();
  });
});
