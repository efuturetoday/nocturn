/**
 * Levels for the screen and a voice detector for the protocol. Pure, so both are tested without a
 * microphone.
 */

/** Root mean square of a block of samples, 0 for an empty one. */
export function rms(samples: Float32Array): number {
  if (samples.length === 0) return 0;
  let sum = 0;
  for (let i = 0; i < samples.length; i++) sum += samples[i] * samples[i];
  return Math.sqrt(sum / samples.length);
}

/**
 * Maps a raw RMS to a 0 to 1 loudness the way ears do, on a log scale: speech sits near -30 dBFS
 * and a whisper near -50, so a linear scale would jump at a shout and sleep through a murmur. Tuned
 * for the voice detector; the screen draws `displayLevel`.
 */
export function loudness(level: number, floorDb = -54, ceilDb = -14): number {
  if (level <= 0) return 0;
  const db = 20 * Math.log10(level);
  return Math.min(1, Math.max(0, (db - floorDb) / (ceilDb - floorDb)));
}

/** The quietest level the screen shows: the scope's 2px bar and an unlit meter. */
export const FLOOR_DB = -60;

/** Root mean square as decibels below full scale, never below `FLOOR_DB`. */
export function dbfs(level: number): number {
  if (level <= 0) return FLOOR_DB;
  return Math.max(FLOOR_DB, Math.min(0, 20 * Math.log10(level)));
}

/** What the screen draws: -60...0 dBFS onto 0 to 1, linear in decibels (a-spec, "the scope trace").
    Wider than `loudness`, which is tuned for deciding whether somebody speaks. */
export function displayLevel(db: number): number {
  return Math.min(1, Math.max(0, (db - FLOOR_DB) / -FLOOR_DB));
}

/**
 * The mean power of whatever was fed since the last `take`, as dBFS: the RMS of one window of the
 * scope, however many blocks or readings fell into it. An empty window reads as the floor.
 */
export class PowerWindow {
  private sum = 0;
  private count = 0;

  /** Add a block of samples. */
  addSamples(samples: Float32Array): void {
    for (let i = 0; i < samples.length; i++) this.sum += samples[i] * samples[i];
    this.count += samples.length;
  }

  /** Add one reading that is already an RMS (an analyser's buffer, a demo level). */
  addRms(level: number): void {
    this.sum += level * level;
    this.count += 1;
  }

  /** The window's level, and a fresh window. */
  take(): number {
    const db = this.count === 0 ? FLOOR_DB : dbfs(Math.sqrt(this.sum / this.count));
    this.reset();
    return db;
  }

  reset(): void {
    this.sum = 0;
    this.count = 0;
  }
}

/**
 * A smoothed level with a fast attack and a slow release, so a syllable lights the meter at once and
 * it settles after it rather than flickering between words. Time-based, not frame-based: the
 * same speech gives the same motion at 30 and at 120 frames a second.
 */
export class LevelMeter {
  private value = 0;

  constructor(
    private readonly attackMs = 40,
    private readonly releaseMs = 260,
  ) {}

  /** Feed the latest raw 0 to 1 loudness and the time since the last call; returns the smoothed level. */
  update(target: number, dtMs: number): number {
    const tau = target > this.value ? this.attackMs : this.releaseMs;
    const k = 1 - Math.exp(-Math.max(0, dtMs) / tau);
    this.value += (target - this.value) * k;
    return this.value;
  }

  get current(): number {
    return this.value;
  }

  reset(): void {
    this.value = 0;
  }
}

export interface VoiceDetectorOptions {
  /** Loudness (0 to 1) above which a block counts as voice. */
  on: number;
  /** Loudness below which it counts as quiet; lower than `on`, so the edge does not chatter. */
  off: number;
  /** Voice must hold this long before it is reported, so a click is not a sentence. */
  minOnMs: number;
  /** Quiet must hold this long before the voice is over, bridging the gaps between words. */
  hangoverMs: number;
}

export const DEFAULT_DETECTOR: VoiceDetectorOptions = { on: 0.32, off: 0.22, minOnMs: 140, hangoverMs: 700 };

/** A hysteresis voice detector over loudness. `update` returns the new state when it changes. */
export class VoiceDetector {
  private speaking = false;
  private above = 0;
  private below = 0;

  constructor(private readonly opts: VoiceDetectorOptions = DEFAULT_DETECTOR) {}

  get active(): boolean {
    return this.speaking;
  }

  update(level: number, dtMs: number): boolean | null {
    if (!this.speaking) {
      this.above = level >= this.opts.on ? this.above + dtMs : 0;
      if (this.above >= this.opts.minOnMs) {
        this.speaking = true;
        this.below = 0;
        return true;
      }
      return null;
    }
    this.below = level <= this.opts.off ? this.below + dtMs : 0;
    if (this.below >= this.opts.hangoverMs) {
      this.speaking = false;
      this.above = 0;
      return false;
    }
    return null;
  }

  reset(): void {
    this.speaking = false;
    this.above = 0;
    this.below = 0;
  }
}

/** Allows an action at most once per interval; used to thin the `voice.speech` ping. */
export class Throttle {
  private next = -Infinity;

  constructor(private readonly everyMs: number) {}

  ready(nowMs: number): boolean {
    if (nowMs < this.next) return false;
    this.next = nowMs + this.everyMs;
    return true;
  }
}
