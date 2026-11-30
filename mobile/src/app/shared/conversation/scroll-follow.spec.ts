import { describe, expect, it } from 'vitest';
import { AT_END_PX, ScrollFollow, distanceToEnd } from './scroll-follow';

/** A conversation 5000px tall in a 700px window, scrolled to `top`. */
const at = (top: number, height = 5000) => ({ top, height, viewport: 700 });
const END = 5000 - 700;

describe('distanceToEnd', () => {
  it('is how far the end lies below the window, never less than 0', () => {
    expect(distanceToEnd(at(END))).toBe(0);
    expect(distanceToEnd(at(END - 300))).toBe(300);
    expect(distanceToEnd(at(END + 10))).toBe(0);
  });
});

describe('ScrollFollow: the key', () => {
  it('stays hidden within one window of the end', () => {
    const f = new ScrollFollow();
    f.scrolled(at(END));
    f.scrolled(at(END - 400));
    expect(f.shown).toBe(false);
    f.scrolled(at(END - 700));
    expect(f.shown).toBe(false);
  });

  it('shows once the end is more than one window below', () => {
    const f = new ScrollFollow();
    f.scrolled(at(END));
    f.scrolled(at(END - 701));
    expect(f.shown).toBe(true);
  });

  it('stays on the way back down and goes only at the end', () => {
    const f = new ScrollFollow();
    f.scrolled(at(END));
    f.scrolled(at(END - 2000));
    f.scrolled(at(END - 300));
    expect(f.shown).toBe(true);
    f.scrolled(at(END - AT_END_PX + 1));
    expect(f.shown).toBe(false);
  });

  it('shows when the conversation grows away from a reader who stays put', () => {
    const f = new ScrollFollow();
    f.scrolled(at(END));
    f.scrolled(at(END - 200));
    expect(f.shown).toBe(false);
    expect(f.grew(at(END - 200, 6000), false)).toBe(false);
    expect(f.shown).toBe(true);
  });
});

describe('ScrollFollow: following', () => {
  it('follows from the start of a chat, and while at the end', () => {
    const f = new ScrollFollow();
    expect(f.grew(at(0), true)).toBe(true);
    f.scrolled(at(END));
    expect(f.grew(at(END, 5200), true)).toBe(true);
  });

  it('starts from the top on a page that opens at its top', () => {
    const f = new ScrollFollow(false);
    expect(f.grew(at(0), true)).toBe(false);
    f.scrolled(at(END));
    expect(f.following).toBe(true);
  });

  it('lets go when the reader scrolls up, and is not pulled down by what arrives', () => {
    const f = new ScrollFollow();
    f.scrolled(at(END));
    f.scrolled(at(END - 300));
    expect(f.following).toBe(false);
    expect(f.grew(at(END - 300, 5400), true)).toBe(false);
  });

  it('stays within the end band when the reader nudges up a little', () => {
    const f = new ScrollFollow();
    f.scrolled(at(END));
    f.scrolled(at(END - AT_END_PX + 10));
    expect(f.following).toBe(true);
  });

  it('a move down short of the end does not take following back; the end does', () => {
    const f = new ScrollFollow();
    f.scrolled(at(END));
    f.scrolled(at(END - 2000));
    f.scrolled(at(END - 1000));
    expect(f.following).toBe(false);
    f.scrolled(at(END));
    expect(f.following).toBe(true);
  });

  it('a jump keeps the place it starts from: the reader can still let go on its way', () => {
    const f = new ScrollFollow();
    f.scrolled(at(END));
    f.scrolled(at(END - 3000));
    f.pin();
    f.scrolled(at(END - 2500));
    f.scrolled(at(END - 2600));
    expect(f.following).toBe(false);
  });

  it('a jump follows on its whole way down, also when the answer grows meanwhile', () => {
    const f = new ScrollFollow();
    f.scrolled(at(END));
    f.scrolled(at(END - 3000));
    f.pin();
    f.scrolled(at(END - 2000));
    expect(f.following).toBe(true);
    expect(f.grew(at(END - 2000, 5300), true)).toBe(true);
  });
});

describe('ScrollFollow: something new', () => {
  it('marks what arrives during an answer while the reader is scrolled up', () => {
    const f = new ScrollFollow();
    f.scrolled(at(END));
    f.scrolled(at(END - 2000));
    f.grew(at(END - 2000, 5100), true);
    expect(f.fresh).toBe(true);
  });

  it('does not mark growth outside an answer (a picture loading)', () => {
    const f = new ScrollFollow();
    f.scrolled(at(END));
    f.scrolled(at(END - 2000));
    f.grew(at(END - 2000, 5100), false);
    expect(f.fresh).toBe(false);
  });

  it('does not mark what the reader follows, and clears at the end', () => {
    const f = new ScrollFollow();
    f.grew(at(END, 5100), true);
    expect(f.fresh).toBe(false);
    f.scrolled(at(END - 2000));
    f.grew(at(END - 2000, 5200), true);
    f.scrolled(at(5200 - 700));
    expect(f.fresh).toBe(false);
  });
});
