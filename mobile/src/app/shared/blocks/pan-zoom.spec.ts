import { describe, expect, it } from 'vitest';
import { IDENTITY, MAX_SCALE, clampView, zoomAt } from './pan-zoom';

describe('zoomAt', () => {
  it('keeps the point zoomed about under the fingers', () => {
    const v = zoomAt(IDENTITY, 2, 100, 50);
    expect(v).toEqual({ s: 2, x: -100, y: -50 });
    // The frame's point (100, 50) shows the picture's (100, 50) before and after.
    expect((100 - v.x) / v.s).toBe(100);
    expect((50 - v.y) / v.s).toBe(50);
  });

  it('never shrinks the picture below its fitted size, nor past the most it magnifies', () => {
    expect(zoomAt(IDENTITY, 0.5, 10, 10)).toEqual(IDENTITY);
    expect(zoomAt({ x: 0, y: 0, s: 6 }, 4, 0, 0).s).toBe(MAX_SCALE);
  });
});

describe('clampView', () => {
  const frame = { width: 300, height: 200 };

  it('keeps the frame covered: no dragging past an edge', () => {
    expect(clampView({ x: 40, y: 30, s: 2 }, frame)).toEqual({ x: 0, y: 0, s: 2 });
    expect(clampView({ x: -900, y: -900, s: 2 }, frame)).toEqual({ x: -300, y: -200, s: 2 });
  });

  it('holds a picture at its fitted size in place', () => {
    expect(clampView({ x: -20, y: 15, s: 1 }, frame)).toEqual(IDENTITY);
  });
});
