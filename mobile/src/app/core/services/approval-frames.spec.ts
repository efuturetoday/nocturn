import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import type { ServerEvent } from '../protocol/nocturn-protocol';
import { ApprovalService } from './approval.service';
import { ConnectionService } from './connection.service';

describe('the frames an open approval names', () => {
  it('are per chat: the same frame number in another chat does not wait', () => {
    const listeners: ((e: ServerEvent) => void)[] = [];
    TestBed.configureTestingModule({
      providers: [
        {
          provide: ConnectionService,
          useValue: {
            state: signal('connected'),
            onEvent: (fn: (e: ServerEvent) => void) => listeners.push(fn),
            send: () => undefined,
          },
        },
      ],
    });
    const approvals = TestBed.inject(ApprovalService);
    const deliver = (e: ServerEvent) => listeners.forEach((l) => l(e));
    deliver({
      type: 'approval.request',
      id: 'a',
      chatId: 'c1',
      frame: 3,
      kind: 'net',
      options: [],
    } as unknown as ServerEvent);
    expect([...approvals.framesIn('c1')]).toEqual([3]);
    expect([...approvals.framesIn('c2')]).toEqual([]);
  });
});
