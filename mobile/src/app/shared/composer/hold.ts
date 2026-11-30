/**
 * The microphone key's gesture, as a messenger's voice note is recorded: hold to record, let go to
 * send, slide left to throw it away, slide up to lock it and go on hands-free. Pure: the composer
 * feeds it pointer positions and does what each step says (`HoldEffect`).
 */

/** How far left a held finger slides to throw the recording away. */
export const CANCEL_PX = 110;
/** How far up a held finger slides to lock the recording. */
export const LOCK_PX = 80;
/** A hold shorter than this is a tap: nothing is sent, and the composer says to hold. */
export const MIN_HOLD_MS = 600;

export type HoldPhase = 'idle' | 'held' | 'locked';

export interface HoldState {
  phase: HoldPhase;
  /** Where the finger went down, and how far it is from there now (left and up are negative). */
  x0: number;
  y0: number;
  dx: number;
  dy: number;
}

export type HoldEvent =
  | { kind: 'down'; x: number; y: number }
  | { kind: 'move'; x: number; y: number }
  | { kind: 'up' }
  /** The system took the pointer (a call, a scroll): the recording is thrown away. */
  | { kind: 'lost' };

/** What the composer does after a step: start recording, lock it, throw it away, send it, or nothing. */
export type HoldEffect = 'start' | 'lock' | 'cancel' | 'send' | null;

export const IDLE: HoldState = { phase: 'idle', x0: 0, y0: 0, dx: 0, dy: 0 };

/** One step of the gesture. A locked recording ignores the pointer: its own keys stop it. */
export function holdStep(s: HoldState, e: HoldEvent): { state: HoldState; effect: HoldEffect } {
  switch (s.phase) {
    case 'idle':
      return e.kind === 'down'
        ? { state: { phase: 'held', x0: e.x, y0: e.y, dx: 0, dy: 0 }, effect: 'start' }
        : { state: s, effect: null };
    case 'held':
      switch (e.kind) {
        case 'move': {
          const next = { ...s, dx: Math.min(0, e.x - s.x0), dy: Math.min(0, e.y - s.y0) };
          // Unbounded, so that of two directions both past their mark the one gone further wins.
          const cancel = -next.dx / CANCEL_PX;
          const lock = -next.dy / LOCK_PX;
          if (cancel >= 1 && cancel >= lock) return { state: IDLE, effect: 'cancel' };
          if (lock >= 1) return { state: { ...next, phase: 'locked', dx: 0, dy: 0 }, effect: 'lock' };
          return { state: next, effect: null };
        }
        case 'up':
          return { state: IDLE, effect: 'send' };
        case 'lost':
          return { state: IDLE, effect: 'cancel' };
        default:
          return { state: s, effect: null };
      }
    case 'locked':
      return { state: s, effect: null };
  }
}

/** How far a held finger is towards cancelling and towards locking, each 0 to 1: what the composer
    draws the slide with. */
export function slide(s: HoldState): { cancel: number; lock: number } {
  if (s.phase !== 'held') return { cancel: 0, lock: 0 };
  const share = (d: number, mark: number): number => Math.max(0, Math.min(1, -d / mark));
  return { cancel: share(s.dx, CANCEL_PX), lock: share(s.dy, LOCK_PX) };
}

/** What a recording that stopped after `ms` becomes: sent, or too short to be one. */
export function outcome(ms: number): 'send' | 'too-short' {
  return ms < MIN_HOLD_MS ? 'too-short' : 'send';
}

/** A duration as a voice note shows it: `0:07`, `1:05`, `12:00`. */
export function clockOf(ms: number): string {
  const s = Math.max(0, Math.floor(ms / 1000));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
}
