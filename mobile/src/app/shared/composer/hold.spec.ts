import { describe, expect, it } from 'vitest';
import { CANCEL_PX, IDLE, LOCK_PX, MIN_HOLD_MS, clockOf, holdStep, outcome, slide, type HoldEvent } from './hold';

/** The state and the effects after a run of events from idle. */
function play(...events: HoldEvent[]) {
  let state = IDLE;
  const effects = [];
  for (const e of events) {
    const step = holdStep(state, e);
    state = step.state;
    if (step.effect) effects.push(step.effect);
  }
  return { state, effects };
}

describe('the microphone key’s hold', () => {
  it('records while held and sends when let go', () => {
    const { state, effects } = play({ kind: 'down', x: 300, y: 700 }, { kind: 'move', x: 290, y: 690 }, { kind: 'up' });
    expect(effects).toEqual(['start', 'send']);
    expect(state.phase).toBe('idle');
  });

  it('throws the recording away when slid left far enough', () => {
    const near = play({ kind: 'down', x: 300, y: 700 }, { kind: 'move', x: 300 - CANCEL_PX + 1, y: 700 });
    expect(near.effects).toEqual(['start']);
    expect(slide(near.state).cancel).toBeGreaterThan(0.9);
    const far = play({ kind: 'down', x: 300, y: 700 }, { kind: 'move', x: 300 - CANCEL_PX, y: 700 }, { kind: 'up' });
    expect(far.effects).toEqual(['start', 'cancel']);
    expect(far.state.phase).toBe('idle');
  });

  it('locks when slid up far enough, and then ignores the finger', () => {
    const { state, effects } = play(
      { kind: 'down', x: 300, y: 700 },
      { kind: 'move', x: 296, y: 700 - LOCK_PX },
      { kind: 'up' },
      { kind: 'move', x: 0, y: 700 },
    );
    expect(effects).toEqual(['start', 'lock']);
    expect(state.phase).toBe('locked');
  });

  it('takes the direction that went further when both are reached', () => {
    const left = play({ kind: 'down', x: 300, y: 700 }, { kind: 'move', x: 300 - 2 * CANCEL_PX, y: 700 - LOCK_PX });
    expect(left.effects).toEqual(['start', 'cancel']);
    const up = play({ kind: 'down', x: 300, y: 700 }, { kind: 'move', x: 300 - CANCEL_PX, y: 700 - 2 * LOCK_PX });
    expect(up.effects).toEqual(['start', 'lock']);
  });

  it('does not count a slide right or down', () => {
    const { state } = play({ kind: 'down', x: 300, y: 700 }, { kind: 'move', x: 500, y: 900 });
    expect(slide(state)).toEqual({ cancel: 0, lock: 0 });
  });

  it('throws the recording away when the system takes the pointer', () => {
    expect(play({ kind: 'down', x: 1, y: 1 }, { kind: 'lost' }).effects).toEqual(['start', 'cancel']);
  });

  it('ignores everything but a press while idle', () => {
    expect(play({ kind: 'up' }, { kind: 'move', x: 1, y: 1 }, { kind: 'lost' }).effects).toEqual([]);
  });
});

describe('a voice note’s length', () => {
  it('is too short below the minimum hold', () => {
    expect(outcome(MIN_HOLD_MS - 1)).toBe('too-short');
    expect(outcome(MIN_HOLD_MS)).toBe('send');
  });

  it('reads as minutes and seconds', () => {
    expect(clockOf(0)).toBe('0:00');
    expect(clockOf(7_900)).toBe('0:07');
    expect(clockOf(65_000)).toBe('1:05');
    expect(clockOf(720_000)).toBe('12:00');
    expect(clockOf(-5)).toBe('0:00');
  });
});
