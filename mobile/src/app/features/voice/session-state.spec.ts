import { describe, it, expect } from 'vitest';
import { INITIAL, MAX_LINES, reduceSession, type SessionEvent, type SessionState } from './session-state';

const run = (events: SessionEvent[], from: SessionState = INITIAL): SessionState => events.reduce(reduceSession, from);
const live = (...more: SessionEvent[]): SessionState => run([{ t: 'daemon', state: 'listening' }, ...more]);

describe('the live session state machine', () => {
  it('connects until the daemon says listening', () => {
    expect(INITIAL.phase).toBe('connecting');
    expect(run([{ t: 'voice', on: true }]).phase).toBe('connecting'); // not yet confirmed
    expect(live().phase).toBe('listening');
  });

  it('speaking while speech plays, listening again when it stops', () => {
    expect(live({ t: 'playing', on: true }).phase).toBe('speaking');
    expect(live({ t: 'playing', on: true }, { t: 'playing', on: false }).phase).toBe('listening');
  });

  it('thinks when the user has handed the turn over and nothing has answered', () => {
    const s = live({ t: 'voice', on: true }, { t: 'voice', on: false });
    expect(s.phase).toBe('thinking');
    expect(reduceSession(s, { t: 'playing', on: true }).phase).toBe('speaking');
  });

  it('does not think when the user is still talking, and takes the turn back when they resume', () => {
    expect(live({ t: 'voice', on: true }).phase).toBe('listening');
    const back = live({ t: 'voice', on: true }, { t: 'voice', on: false }, { t: 'voice', on: true });
    expect(back.phase).toBe('listening');
  });

  it('thinks after a tool finished while nothing is playing, and not while speaking', () => {
    expect(live({ t: 'tool', name: 'clock', ok: true }).phase).toBe('thinking');
    expect(live({ t: 'playing', on: true }, { t: 'tool', name: 'clock', ok: true }).phase).toBe('speaking');
    expect(live({ t: 'tool', name: 'clock', ok: true }).tool).toBe('clock');
  });

  it('stops saying thinking after a settle', () => {
    expect(live({ t: 'tool', name: 'x', ok: true }, { t: 'settle' }).phase).toBe('listening');
  });

  it('shows the approval state until the daemon says the decision is made', () => {
    const s = live({ t: 'daemon', state: 'approval' });
    expect(s.phase).toBe('approval');
    const decided = reduceSession(s, { t: 'daemon', state: 'thinking' });
    expect(decided.phase).toBe('thinking');
    expect(reduceSession(decided, { t: 'settle' }).phase).toBe('listening'); // nothing came
  });

  it('a decision made while speech plays leaves it speaking', () => {
    const s = live({ t: 'daemon', state: 'approval' }, { t: 'playing', on: true });
    const decided = reduceSession(s, { t: 'daemon', state: 'thinking' });
    expect(decided.phase).toBe('speaking');
    expect(reduceSession(decided, { t: 'playing', on: false }).phase).toBe('listening');
  });

  it('leaves the approval state by itself when speech starts playing', () => {
    const s = live({ t: 'daemon', state: 'approval' }, { t: 'playing', on: true });
    expect(s.phase).toBe('speaking');
    expect(reduceSession(s, { t: 'playing', on: false }).phase).toBe('listening'); // not back in approval
  });

  it('an approval outranks the user speaking', () => {
    expect(live({ t: 'voice', on: true }, { t: 'daemon', state: 'approval' }).phase).toBe('approval');
  });

  it('a barge-in stops the speaking at once and does not leave it thinking', () => {
    const s = live({ t: 'playing', on: true }, { t: 'interrupt' });
    expect(s.phase).toBe('listening');
  });

  it('ends when the daemon says idle, and nothing moves it afterwards', () => {
    const s = live({ t: 'daemon', state: 'idle' });
    expect(s.phase).toBe('ended');
    expect(reduceSession(s, { t: 'daemon', state: 'listening' })).toBe(s);
    expect(reduceSession(s, { t: 'playing', on: true }).phase).toBe('ended');
  });

  it('ends with a reason', () => {
    expect(live({ t: 'end', because: 'lost' }).endedBecause).toBe('lost');
  });

  it('ignores a daemon state it does not know', () => {
    const s = live();
    expect(reduceSession(s, { t: 'daemon', state: 'dreaming' })).toBe(s);
  });

  it('collects transcript lines in order with growing ids', () => {
    const s = live({ t: 'said', role: 'user', text: 'hello' }, { t: 'said', role: 'assistant', text: 'hi there' });
    expect(s.lines).toEqual([
      { id: 1, role: 'user', text: 'hello' },
      { id: 2, role: 'assistant', text: 'hi there' },
    ]);
  });

  it('drops a line from a role it does not know, and bounds the transcript', () => {
    expect(live({ t: 'said', role: 'tool', text: 'x' }).lines).toHaveLength(0);
    const many = live(
      ...Array.from({ length: MAX_LINES + 5 }, (_, i): SessionEvent => ({ t: 'said', role: 'user', text: String(i) })),
    );
    expect(many.lines).toHaveLength(MAX_LINES);
    expect(many.lines.at(-1)?.text).toBe(String(MAX_LINES + 4));
  });
});

describe('what the voice screen shows besides the phase', () => {
  const ask = {
    id: 'ap-1',
    kind: 'mail.send',
    target: 'anna@example.org',
    options: [{ id: 'once', recall: 'never' as const }],
  };

  it('shows the words being heard until the user’s line is committed', () => {
    const s = live({ t: 'heard', text: 'And send Anna the', tail: 'new time for' });
    expect(s.heard).toEqual({ text: 'And send Anna the', tail: 'new time for' });
    expect(reduceSession(s, { t: 'said', role: 'assistant', text: 'x' }).heard).not.toBeNull();
    expect(reduceSession(s, { t: 'said', role: 'user', text: 'And send Anna the new time.' }).heard).toBeNull();
    expect(reduceSession(s, { t: 'heard', text: '', tail: '' }).heard).toBeNull();
  });

  it('holds the voice’s approval until it is answered, and ignores another id', () => {
    const s = live({ t: 'ask', ask }, { t: 'daemon', state: 'approval' });
    expect(s.phase).toBe('approval');
    expect(s.ask?.id).toBe('ap-1');
    expect(reduceSession(s, { t: 'answered', id: 'other' })).toBe(s);
    expect(reduceSession(s, { t: 'answered', id: 'ap-1' }).ask).toBeNull();
  });

  it('a re-presented approval is the same one', () => {
    const s = live({ t: 'ask', ask });
    expect(reduceSession(s, { t: 'ask', ask: { ...ask } })).toBe(s);
  });
});
