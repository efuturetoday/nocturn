import { chatWhen, searchChats, userChats } from './chat-groups';
import type { Chat } from '../../core/protocol/nocturn-protocol';

const chat = (id: string, updated: string, extra: Partial<Chat> = {}): Chat =>
  ({ id, name: id, updated, source: 'user', ...extra }) as Chat;

describe('chat groups', () => {
  const now = new Date(2026, 5, 10, 15, 0);
  const at = (d: number, h: number) => new Date(2026, 5, d, h).toISOString();

  it('keeps user chats, newest first', () => {
    const list = userChats([chat('a', at(9, 8)), chat('b', at(10, 8)), chat('r', at(10, 9), { source: 'agent' })]);
    expect(list.map((c) => c.id)).toEqual(['b', 'a']);
  });

  it('says when a chat last moved as a mailbox does', () => {
    const t = now.getTime();
    expect(chatWhen(new Date(2026, 5, 10, 9, 5).toISOString(), t)).toBe('09:05');
    expect(chatWhen(at(9, 23), t)).toBe('Yesterday');
    expect(chatWhen(at(7, 8), t)).toMatch(/^[A-Z][a-z]{2}$/);
    expect(chatWhen(at(1, 8), t)).toMatch(/1 Jun|Jun 1/);
  });

  it('searches name and preview', () => {
    const l = [chat('Lisbon', at(10, 9)), chat('x', at(10, 9), { preview: 'dentist' })];
    expect(searchChats(l, 'DENT').map((c) => c.id)).toEqual(['x']);
    expect(searchChats(l, ' ').length).toBe(2);
  });
});
