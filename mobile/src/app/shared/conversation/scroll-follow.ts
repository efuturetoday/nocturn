/** Where a scroll stands: its top, the height of what scrolls, and the height of the window onto it. */
export interface ScrollMetrics {
  readonly top: number;
  readonly height: number;
  readonly viewport: number;
}

/** Within this many pixels of the end a conversation counts as read to its end. */
export const AT_END_PX = 80;

/** How far the end of what scrolls lies below the window's bottom edge. */
export function distanceToEnd(m: ScrollMetrics): number {
  return Math.max(0, m.height - m.top - m.viewport);
}

/**
 * Whether a conversation follows its newest message, and whether the key that jumps to it shows.
 *
 * - **Following** holds while the reader is at the end: what arrives (a streamed answer, a new
 *   message, the keyboard taking room) scrolls the end into view. Only the reader's own move up
 *   lets go of it; reaching the end again takes it back. A move down that stops short of the end
 *   changes nothing, so the jump's own smooth scroll never lets go on its way.
 * - **Shown**: the key appears once the end lies more than one window below, and goes at the end.
 *   Between the two it keeps what it was, so it does not flicker at a threshold.
 * - **Fresh**: something arrived while an answer ran and the reader was elsewhere; the key carries
 *   an LED until the reader is back at the end.
 *
 * Pure state, no DOM: `ScrollEnd` (scroll-end.ts) feeds it the scroll's numbers and does what it says.
 */
export class ScrollFollow {
  following: boolean;
  shown = false;
  fresh = false;
  private lastTop: number | null = null;

  constructor(following = true) {
    this.following = following;
  }

  /** The scroll moved: by the reader's finger, or by a jump. */
  scrolled(m: ScrollMetrics): void {
    const d = distanceToEnd(m);
    if (d <= AT_END_PX) {
      this.following = true;
      this.shown = false;
      this.fresh = false;
    } else {
      if (this.lastTop !== null && m.top < this.lastTop) this.following = false;
      if (d > m.viewport) this.shown = true;
    }
    this.lastTop = m.top;
  }

  /** What scrolls grew or its window changed size. True when the caller should scroll to the end. */
  grew(m: ScrollMetrics, live: boolean): boolean {
    if (this.following) return true;
    if (live) this.fresh = true;
    if (distanceToEnd(m) > m.viewport) this.shown = true;
    return false;
  }

  /** Follow again from here (the jump key, a page shown again): the end is where the reader goes. */
  pin(): void {
    this.following = true;
  }
}
