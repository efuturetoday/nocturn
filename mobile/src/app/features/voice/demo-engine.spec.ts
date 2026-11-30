import { describe, it, expect } from 'vitest';
import { DEMO_VOICE } from '../../core/demo/data/voice';
import { DemoEngine } from './demo-engine';

describe('DemoEngine', () => {
  it('is quiet before anyone speaks', () => {
    const s = new DemoEngine().sample(500);
    expect(s.voice).toBe(false);
    expect(s.playing).toBe(false);
    expect(s.mic).toBeLessThan(0.1);
  });

  it('has the user speaking in the script’s windows, with a microphone level', () => {
    const e = new DemoEngine();
    const mid = (DEMO_VOICE.userA[0] + DEMO_VOICE.userA[1]) / 2;
    const s = e.sample(mid);
    expect(s.voice).toBe(true);
    expect(s.playing).toBe(false);
    expect(s.mic).toBeGreaterThan(0.1);
  });

  it('has the assistant speaking in its window, with a loudspeaker level', () => {
    const e = new DemoEngine();
    const s = e.sample((DEMO_VOICE.replyA[0] + DEMO_VOICE.replyA[1]) / 2);
    expect(s.playing).toBe(true);
    expect(s.out).toBeGreaterThan(0.05);
    expect(s.voice).toBe(false);
  });

  it('fades at the edge of a window rather than starting on a cliff', () => {
    const e = new DemoEngine();
    expect(e.sample(DEMO_VOICE.replyA[0]).out).toBeLessThan(0.05);
  });

  it('speaks after the decision, relative to when it was made', () => {
    const e = new DemoEngine();
    const t = 20_000;
    expect(e.sample(t + DEMO_VOICE.afterDecisionSpeakAt + 1000).playing).toBe(false);
    e.decided(t);
    expect(e.sample(t + DEMO_VOICE.afterDecisionSpeakAt + 1000).playing).toBe(true);
    expect(e.sample(t + DEMO_VOICE.afterDecisionSpeakAt + DEMO_VOICE.afterDecisionSpeakMs + 500).playing).toBe(false);
  });

  it('is deterministic: the same moment always looks the same', () => {
    expect(new DemoEngine().sample(7000)).toEqual(new DemoEngine().sample(7000));
  });
});
