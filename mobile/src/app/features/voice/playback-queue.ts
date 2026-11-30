/**
 * The downlink's bookkeeping, apart from Web Audio: when each frame of speech starts so that the
 * frames join without a gap, and how much credit the daemon is owed.
 *
 * Both exist because the daemon sends only what it has been granted (`voice.credit`) and the device
 * is the only clock that knows how much has actually been played. Granting the whole buffer when a
 * session opens and a little more as frames finish keeps the daemon's backlog in its own queue,
 * where an interruption can still discard it, rather than in the phone's.
 */

/** What the phone grants the daemon when a session opens: two seconds of speech at 16 kHz mono PCM16. */
export const INITIAL_CREDIT_BYTES = 16_000 * 2 * 2;

/** The head start the first frame of a burst gets, so the next frame is in hand before it ends. */
export const LEAD_SECONDS = 0.08;

/**
 * Gapless scheduling on a clock. `place` returns the start time for a frame of the given length: the
 * moment the previous one ends, or `now + lead` when the queue ran dry (the daemon's speech arrived
 * late, or this is the first of a reply), and remembers where this one ends.
 */
export class GaplessScheduler {
  private end = 0;

  constructor(private readonly lead: number = LEAD_SECONDS) {}

  place(now: number, seconds: number): number {
    const start = Math.max(this.end, now + (this.end > now ? 0 : this.lead));
    this.end = start + seconds;
    return start;
  }

  /** Seconds of speech scheduled and not yet played. */
  buffered(now: number): number {
    return Math.max(0, this.end - now);
  }

  /** True while something scheduled has not finished. */
  playing(now: number): boolean {
    return this.end > now;
  }

  /** Forget everything scheduled, as after an interruption. */
  clear(): void {
    this.end = 0;
  }
}

/**
 * What the daemon is owed. Bytes are credited back when a frame has played, and all at once when the
 * queue is flushed, because the daemon's own count still holds them as outstanding.
 */
export class CreditLedger {
  private queued = 0;

  /** A frame arrived and sits in the phone's queue. */
  received(bytes: number): void {
    this.queued += bytes;
  }

  /** A frame finished playing; returns the credit to hand back to the daemon. */
  played(bytes: number): number {
    const freed = Math.min(bytes, this.queued);
    this.queued -= freed;
    return freed;
  }

  /** The queue was dropped; returns everything that was waiting, to credit back at once. */
  flushed(): number {
    const freed = this.queued;
    this.queued = 0;
    return freed;
  }

  get outstanding(): number {
    return this.queued;
  }
}

/**
 * Batches small credit grants so the uplink carries a message every few frames rather than one per
 * 20 ms frame, without ever sitting on enough to starve the daemon.
 */
export class CreditBatcher {
  private owed = 0;

  constructor(private readonly threshold: number = 3_200) {}

  /** Add credit; returns what to send now, or 0 to keep batching. */
  add(bytes: number): number {
    this.owed += bytes;
    if (this.owed < this.threshold) return 0;
    const out = this.owed;
    this.owed = 0;
    return out;
  }

  /** Whatever is held, for a flush (an interruption frees a lot and must not wait). */
  drain(extra = 0): number {
    const out = this.owed + extra;
    this.owed = 0;
    return out;
  }
}
