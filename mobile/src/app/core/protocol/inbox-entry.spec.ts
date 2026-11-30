import { describe, it, expect } from 'vitest';
import type { ApprovalEntry, InboxEntry } from './generated/view';

// The inbox's items are one envelope with a detail typed by its kind (internal/view/inbox.go): the
// compiler narrows the detail on `kind`, so what answers an item is read without parsing its id.
describe('InboxEntry', () => {
  const items: InboxEntry[] = [
    {
      id: 'waiting:w1',
      kind: 'approval',
      read: false,
      waiting: true,
      detail: { approvalId: 'w1', kind: 'net', target: 'a.example.com', expiresAt: '2026-03-01T09:32:00Z' },
    },
    {
      id: 'pairing:j1',
      kind: 'pairing',
      read: false,
      waiting: true,
      title: 'tablet',
      detail: { joinId: 'j1', platform: 'android' },
    },
    { id: 'run:r1', kind: 'run', read: true, chatId: 'r1', detail: { agent: 'backup', err: 'context canceled' } },
    {
      id: 'remind:r2',
      kind: 'remind',
      read: false,
      title: 'Timer',
      message: 'stand up',
      detail: { itemId: 'w-1', type: 'task' },
    },
    { id: 'approval:a1', kind: 'approval', read: true, detail: { kind: 'net', outcome: 'denied' } },
  ];

  it('narrows the detail by kind', () => {
    const answers = items.flatMap((it) => {
      switch (it.kind) {
        case 'approval':
          return it.detail.approvalId ? [it.detail.approvalId] : [];
        case 'pairing':
          return [it.detail.joinId];
        case 'run':
          return [it.detail.agent];
        default:
          return [];
      }
    });
    expect(answers).toEqual(['w1', 'j1', 'backup']);
  });

  it('lists the approvals as approval.history does', () => {
    const history = items.filter((it): it is ApprovalEntry => it.kind === 'approval');
    expect(history.map((it) => it.detail.outcome ?? 'waiting')).toEqual(['waiting', 'denied']);
  });
});
