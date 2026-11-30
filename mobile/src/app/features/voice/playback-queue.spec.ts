import { describe, it, expect } from 'vitest';
import { CreditBatcher, CreditLedger, GaplessScheduler, INITIAL_CREDIT_BYTES, LEAD_SECONDS } from './playback-queue';

describe('GaplessScheduler', () => {
  it('starts the first frame a short lead after now', () => {
    const s = new GaplessScheduler();
    expect(s.place(10, 0.02)).toBeCloseTo(10 + LEAD_SECONDS, 9);
  });

  it('places the next frame exactly where the last one ends, so there is no gap', () => {
    const s = new GaplessScheduler();
    const a = s.place(10, 0.02);
    const b = s.place(10.001, 0.02);
    const c = s.place(10.002, 0.02);
    expect(b).toBeCloseTo(a + 0.02, 9);
    expect(c).toBeCloseTo(a + 0.04, 9);
  });

  it('re-leads after an underrun instead of scheduling into the past', () => {
    const s = new GaplessScheduler();
    s.place(10, 0.02);
    const later = s.place(12, 0.02); // the daemon was late
    expect(later).toBeCloseTo(12 + LEAD_SECONDS, 9);
  });

  it('reports what is buffered and when it is playing', () => {
    const s = new GaplessScheduler();
    expect(s.playing(0)).toBe(false);
    s.place(1, 0.5);
    expect(s.playing(1.2)).toBe(true);
    expect(s.buffered(1)).toBeCloseTo(0.5 + LEAD_SECONDS, 9);
    expect(s.playing(2)).toBe(false);
    expect(s.buffered(2)).toBe(0);
  });

  it('forgets everything on clear', () => {
    const s = new GaplessScheduler();
    s.place(1, 5);
    s.clear();
    expect(s.playing(1.1)).toBe(false);
    expect(s.place(1.1, 0.02)).toBeCloseTo(1.1 + LEAD_SECONDS, 9);
  });
});

describe('CreditLedger', () => {
  it('credits back what has played, once', () => {
    const l = new CreditLedger();
    l.received(640);
    l.received(640);
    expect(l.played(640)).toBe(640);
    expect(l.outstanding).toBe(640);
    expect(l.played(640)).toBe(640);
    expect(l.played(640)).toBe(0);
  });

  it('credits back everything still waiting when the queue is flushed', () => {
    const l = new CreditLedger();
    l.received(640);
    l.received(640);
    l.played(640);
    expect(l.flushed()).toBe(640);
    expect(l.outstanding).toBe(0);
  });
});

describe('CreditBatcher', () => {
  it('holds small grants and releases them together', () => {
    const b = new CreditBatcher(1000);
    expect(b.add(640)).toBe(0);
    expect(b.add(640)).toBe(1280);
    expect(b.add(640)).toBe(0);
  });

  it('drains at once on an interruption, with what the flush freed', () => {
    const b = new CreditBatcher(1000);
    b.add(640);
    expect(b.drain(2000)).toBe(2640);
    expect(b.drain()).toBe(0);
  });

  it('the first grant is two seconds of 16 kHz PCM16', () => {
    expect(INITIAL_CREDIT_BYTES).toBe(64000);
  });
});
