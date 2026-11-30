import { describe, it, expect } from 'vitest';
import { CAPACITY, DECAY_MS, STEP_MS, ScopeModel, TICK_MS } from './scope-model';

const steady = (v: number) => () => v;

describe('the scope trace', () => {
  it('starts as the line', () => {
    const m = new ScopeModel();
    for (let age = 0; age < CAPACITY; age++) expect(m.at(age)).toBe(0);
  });

  it('enters one bar per step at the right, the level of that window', () => {
    const m = new ScopeModel();
    let n = 0;
    const sample = () => [0.2, 0.5, 0.9][n++];
    m.step(STEP_MS * 3, 'live', sample);
    expect([m.at(2), m.at(1), m.at(0)]).toEqual([0.2, 0.5, 0.9].map(Math.fround));
  });

  it('does not shift between steps, and carries the remainder over', () => {
    const m = new ScopeModel();
    let reads = 0;
    const sample = () => (reads++, 1);
    m.step(STEP_MS - 1, 'live', sample);
    expect(reads).toBe(0);
    expect(m.at(0)).toBe(0);
    m.step(1, 'live', sample);
    expect(reads).toBe(1);
    expect(m.at(0)).toBe(1);
  });

  it('shifts at the same pace at 30 and at 120 frames a second', () => {
    const slow = new ScopeModel();
    const fast = new ScopeModel();
    let a = 0;
    let b = 0;
    for (let t = 0; t < 1000; t += 1000 / 30) slow.step(1000 / 30, 'live', () => (a++, 0.5));
    for (let t = 0; t < 1000; t += 1000 / 120) fast.step(1000 / 120, 'live', () => (b++, 0.5));
    expect(Math.abs(a - b)).toBeLessThanOrEqual(1);
    expect(a).toBe(Math.floor(1000 / STEP_MS));
  });

  it('clamps a level outside 0 to 1', () => {
    const m = new ScopeModel();
    m.step(STEP_MS, 'live', steady(3));
    m.step(STEP_MS, 'live', steady(-1));
    expect([m.at(1), m.at(0)]).toEqual([1, 0]);
  });

  it('thinking flattens what was there to the line over 300 ms, linearly', () => {
    const m = new ScopeModel();
    m.step(STEP_MS * 10, 'live', steady(0.8));
    const before = m.at(5);
    m.step(DECAY_MS / 2, 'flat', steady(1));
    // The bar that was 5 steps old has moved on by the bars thinking pushed; it is at half height.
    const pushed = Math.floor(DECAY_MS / 2 / STEP_MS);
    expect(m.at(5 + pushed)).toBeCloseTo(before / 2, 5);
    m.step(DECAY_MS, 'flat', steady(1));
    for (let age = 0; age < 20; age++) expect(m.at(age)).toBe(0);
  });

  it('thinking enters empty bars whatever the microphone hears', () => {
    const m = new ScopeModel();
    m.step(STEP_MS * 4, 'flat', steady(1));
    for (let age = 0; age < 4; age++) expect(m.at(age)).toBe(0);
  });

  it('runs a tick along the line once a second while thinking, and only then', () => {
    const m = new ScopeModel();
    expect(m.tick).toBeNull();
    m.step(0, 'flat', steady(0));
    expect(m.tick).toBe(0);
    m.step(TICK_MS / 4, 'flat', steady(0));
    expect(m.tick).toBeCloseTo(0.25, 5);
    m.step(TICK_MS, 'flat', steady(0)); // capped at 250 ms a frame, so a quarter on
    expect(m.tick).toBeCloseTo(0.5, 5);
    m.step(16, 'live', steady(0));
    expect(m.tick).toBeNull();
  });

  it('after thinking, new bars are drawn at their own height, the old ones stay flat', () => {
    const m = new ScopeModel();
    m.step(STEP_MS * 5, 'live', steady(0.8));
    m.step(DECAY_MS / 3, 'flat', steady(0));
    m.step(STEP_MS, 'live', steady(0.6));
    expect(m.at(0)).toBeCloseTo(0.6, 5);
    expect(m.at(6)).toBeLessThan(0.8 * 0.7);
  });

  it('waiting for an approval holds the trace exactly where it was', () => {
    const m = new ScopeModel();
    m.step(STEP_MS * 8, 'live', steady(0.7));
    const frozen = Array.from({ length: 10 }, (_, i) => m.at(i));
    let reads = 0;
    expect(m.step(5000, 'held', () => (reads++, 1))).toBe(true); // the mode changed
    expect(m.step(5000, 'held', () => (reads++, 1))).toBe(false);
    expect(reads).toBe(0);
    expect(Array.from({ length: 10 }, (_, i) => m.at(i))).toEqual(frozen);
  });

  it('reduced motion is the still line: nothing enters and nothing moves', () => {
    const m = new ScopeModel();
    m.step(STEP_MS * 8, 'live', steady(0.7));
    m.step(1000, 'still', steady(1));
    expect(m.step(1000, 'still', steady(1))).toBe(false);
    for (let age = 0; age < 20; age++) expect(m.at(age)).toBe(0);
    expect(m.tick).toBeNull();
  });

  it('a long stall is not caught up bar by bar', () => {
    const m = new ScopeModel();
    let reads = 0;
    m.step(10_000, 'live', () => (reads++, 0.5));
    expect(reads).toBeLessThanOrEqual(Math.ceil(250 / STEP_MS));
  });
});
