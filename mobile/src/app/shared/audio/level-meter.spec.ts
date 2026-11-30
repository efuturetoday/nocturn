import { describe, it, expect } from 'vitest';
import {
  DEFAULT_DETECTOR,
  FLOOR_DB,
  LevelMeter,
  PowerWindow,
  Throttle,
  VoiceDetector,
  dbfs,
  displayLevel,
  loudness,
  rms,
} from './level-meter';

describe('rms and loudness', () => {
  it('is zero for nothing and the amplitude over root two for a sine', () => {
    expect(rms(new Float32Array(0))).toBe(0);
    const s = new Float32Array(1000).map((_, i) => 0.5 * Math.sin((2 * Math.PI * i) / 100));
    expect(rms(s)).toBeCloseTo(0.5 / Math.SQRT2, 3);
  });

  it('maps decibels onto 0 to 1 and clamps', () => {
    expect(loudness(0)).toBe(0);
    expect(loudness(0.0001)).toBe(0); // -80 dBFS
    expect(loudness(1)).toBe(1);
    expect(loudness(10 ** (-34 / 20))).toBeCloseTo(0.5, 5); // midway between -54 and -14
  });

  it('is monotonic: louder never reads quieter', () => {
    let prev = -1;
    for (let db = -70; db <= 0; db += 5) {
      const l = loudness(10 ** (db / 20));
      expect(l).toBeGreaterThanOrEqual(prev);
      prev = l;
    }
  });
});

describe('the screen’s level', () => {
  it('reads decibels below full scale, clamped to the floor', () => {
    expect(dbfs(1)).toBe(0);
    expect(dbfs(0.1)).toBeCloseTo(-20, 5);
    expect(dbfs(0)).toBe(FLOOR_DB);
    expect(dbfs(1e-9)).toBe(FLOOR_DB);
  });

  it('maps -60...0 dB linearly onto 0 to 1', () => {
    expect(displayLevel(FLOOR_DB)).toBe(0);
    expect(displayLevel(-30)).toBeCloseTo(0.5, 5);
    expect(displayLevel(0)).toBe(1);
    expect(displayLevel(-90)).toBe(0);
  });

  it('a window is the RMS of everything fed since the last take, then starts afresh', () => {
    const w = new PowerWindow();
    expect(w.take()).toBe(FLOOR_DB); // nothing fed
    w.addSamples(new Float32Array(100).fill(0.1));
    w.addSamples(new Float32Array(100).fill(-0.1));
    expect(w.take()).toBeCloseTo(-20, 5);
    expect(w.take()).toBe(FLOOR_DB);
    w.addRms(0.1);
    w.addRms(0.1);
    expect(w.take()).toBeCloseTo(-20, 5);
  });
});

describe('LevelMeter', () => {
  it('rises faster than it falls', () => {
    const up = new LevelMeter();
    up.update(1, 40);
    const rise = up.current;
    const down = new LevelMeter();
    down.update(1, 10_000); // settle at 1
    down.update(0, 40);
    const fall = 1 - down.current;
    expect(rise).toBeGreaterThan(fall * 2);
  });

  it('converges on a steady target and gives the same motion at any frame rate', () => {
    const a = new LevelMeter();
    const b = new LevelMeter();
    for (let i = 0; i < 100; i++) a.update(0.8, 10);
    for (let i = 0; i < 25; i++) b.update(0.8, 40);
    expect(a.current).toBeCloseTo(b.current, 3);
    expect(a.current).toBeGreaterThan(0.79);
  });

  it('resets', () => {
    const m = new LevelMeter();
    m.update(1, 1000);
    m.reset();
    expect(m.current).toBe(0);
  });
});

describe('VoiceDetector', () => {
  const o = DEFAULT_DETECTOR;

  it('ignores a click shorter than minOnMs', () => {
    const d = new VoiceDetector();
    expect(d.update(1, o.minOnMs - 20)).toBeNull();
    expect(d.update(0, 20)).toBeNull(); // quiet resets the count
    expect(d.update(1, o.minOnMs - 20)).toBeNull();
    expect(d.active).toBe(false);
  });

  it('reports voice once it has held, and a pause shorter than the hangover does not end it', () => {
    const d = new VoiceDetector();
    expect(d.update(1, o.minOnMs)).toBe(true);
    expect(d.update(0, o.hangoverMs - 100)).toBeNull(); // between two words
    expect(d.update(1, 20)).toBeNull(); // voice again: the hangover starts over
    expect(d.update(0, o.hangoverMs - 100)).toBeNull();
    expect(d.active).toBe(true);
  });

  it('ends after a full hangover of quiet', () => {
    const d = new VoiceDetector();
    d.update(1, o.minOnMs);
    expect(d.update(0, o.hangoverMs)).toBe(false);
    expect(d.active).toBe(false);
  });

  it('has hysteresis: a level between off and on neither starts nor ends voice', () => {
    const mid = (o.on + o.off) / 2;
    const d = new VoiceDetector();
    expect(d.update(mid, 1000)).toBeNull();
    d.update(1, o.minOnMs);
    expect(d.update(mid, 5000)).toBeNull();
    expect(d.active).toBe(true);
  });
});

describe('Throttle', () => {
  it('lets one through per interval', () => {
    const t = new Throttle(500);
    expect(t.ready(0)).toBe(true);
    expect(t.ready(100)).toBe(false);
    expect(t.ready(499)).toBe(false);
    expect(t.ready(500)).toBe(true);
  });
});
