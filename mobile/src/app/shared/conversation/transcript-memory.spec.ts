import { describe, expect, it } from 'vitest';
import { snapshotStamps } from './transcript-memory';
import type { TimedMessage } from './chat.contract';

const T = (min: number): string => new Date(Date.UTC(2026, 10, 29, 16, min)).toISOString();

describe('snapshotStamps', () => {
  it('times a turn’s merged answer by its last message that says something', () => {
    const messages: TimedMessage[] = [
      { role: 'user', content: 'Put Immich on nas-2.', at: T(31) },
      { role: 'assistant', content: '', at: T(31) },
      { role: 'tool', content: '{}', toolCallID: 't1' },
      { role: 'assistant', content: 'Done.', at: T(32) },
      { role: 'user', content: 'Thanks.', at: T(40) },
    ];
    expect(snapshotStamps(messages)).toEqual([Date.parse(T(31)), Date.parse(T(32)), Date.parse(T(40))]);
  });

  it('without times, takes the chat’s created for the first message and updated for the last answer', () => {
    const messages: TimedMessage[] = [
      { role: 'user', content: 'a' },
      { role: 'assistant', content: 'b' },
      { role: 'user', content: 'c' },
      { role: 'assistant', content: 'd' },
    ];
    expect(snapshotStamps(messages, { created: T(1), updated: T(9) })).toEqual([
      Date.parse(T(1)),
      null,
      null,
      Date.parse(T(9)),
    ]);
  });
});
