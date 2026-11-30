/**
 * The scope trace as numbers (a-spec, section 3): the last four seconds of level as a row of bars,
 * newest at the right. The model keeps the bars and the clock; the canvas (`scope.ts`) only draws
 * what it holds, so every rule of the motion is tested here without a canvas.
 *
 * Modes, one per thing the conversation can be doing:
 *
 * - `live`: every `STEP_MS` the row shifts one bar left and a new bar enters at the right, the level
 *   of that window (listening: the microphone; speaking: the loudspeaker).
 * - `flat`: thinking. The row keeps shifting with empty bars and what was there decays to the line
 *   over `DECAY_MS`; a tick travels along the centre line once a second.
 * - `held`: waiting for an approval. Nothing moves; the canvas draws the frozen row smaller, in the
 *   held colour.
 * - `still`: reduced motion. The row is the line and nothing moves; the meter alone shows the level.
 */

export type ScopeMode = 'live' | 'flat' | 'held' | 'still';

/** One bar every 57 ms: four seconds over seventy bars (`--n-scope-step`). */
export const STEP_MS = 57;
/** How long thinking takes to flatten what was there. */
export const DECAY_MS = 300;
/** One pass of the thinking tick. */
export const TICK_MS = 1000;
/** More bars than any phone is wide: the canvas draws as many of the newest as fit. */
export const CAPACITY = 160;
/** A frame later than this (a hidden tab, a stall) is not caught up bar by bar. */
const MAX_DT_MS = 250;

export class ScopeModel {
  private readonly bars = new Float32Array(CAPACITY);
  /** Index of the newest bar. */
  private head = 0;
  private clock = 0;
  /** Thinking's fade of the bars that were there when it began, 1 = untouched. */
  private fade = 1;
  /** Where the thinking tick is, 0 (left) to 1 (right). */
  private tickAt = 0;
  private current: ScopeMode = 'live';

  get mode(): ScopeMode {
    return this.current;
  }

  /** The thinking tick's position, 0 to 1, or null when it is not shown. */
  get tick(): number | null {
    return this.current === 'flat' ? this.tickAt : null;
  }

  /**
   * Advance by `dtMs` in `mode`. `sample` is the level of the window just ended (0 to 1); it is read
   * once per bar that enters, and also in `flat` so the window does not carry thinking's silence into
   * the first bar after it. Returns whether anything a canvas draws has changed.
   */
  step(dtMs: number, mode: ScopeMode, sample: () => number): boolean {
    let changed = this.enter(mode);
    if (mode === 'held' || mode === 'still') return changed;
    const dt = Math.min(MAX_DT_MS, Math.max(0, dtMs));

    if (mode === 'flat') {
      if (this.fade > 0) {
        this.fade = Math.max(0, this.fade - dt / DECAY_MS);
        changed = true;
      }
      this.tickAt = (this.tickAt + dt / TICK_MS) % 1;
      changed = true;
    }

    this.clock += dt;
    while (this.clock >= STEP_MS) {
      this.clock -= STEP_MS;
      const level = sample();
      this.push(mode === 'live' ? Math.min(1, Math.max(0, level)) : 0);
      changed = true;
    }
    return changed;
  }

  /** The bar `age` steps old (0 = newest), 0 to 1 as drawn. */
  at(age: number): number {
    if (age < 0 || age >= CAPACITY) return 0;
    return this.bars[(this.head - age + CAPACITY) % CAPACITY] * this.fade;
  }

  private push(level: number): void {
    // Only `flat` fades, and it pushes empty bars, so a bar entering is never caught by the fade.
    this.head = (this.head + 1) % CAPACITY;
    this.bars[this.head] = level;
  }

  private bake(): void {
    for (let i = 0; i < CAPACITY; i++) this.bars[i] *= this.fade;
    this.fade = 1;
  }

  private enter(mode: ScopeMode): boolean {
    if (mode === this.current) return false;
    const from = this.current;
    this.current = mode;
    if (from === 'flat') this.bake();
    if (mode === 'flat') this.tickAt = 0;
    if (mode === 'still') this.bars.fill(0);
    this.clock = 0;
    return true;
  }
}
