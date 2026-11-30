/**
 * What a voice session is doing, as a pure function of what has happened. The service feeds it
 * protocol events and measurements (the phone's own voice detector, the playback queue); the screen
 * and the scope read the result. Nothing here touches Web Audio, the socket or a clock, so every
 * transition is tested directly.
 *
 * The daemon reports only what it alone sees: the session open (`listening`, once), a decision
 * pending on a phone (`approval`), that decision made (`thinking`) and the end (`idle`). Speaking is
 * not among them, and is not meant to be: a round trip is slower than a person's sense of immediacy,
 * so a device derives it from what it sees itself, the way the satellite does: speech playing is
 * speaking, a hand-over of the turn that nothing has answered yet is thinking.
 */

import type { ApprovalOption } from '../../core/protocol/nocturn-protocol';

export type Phase =
  /** Waiting for the daemon to confirm the session. */
  | 'connecting'
  | 'listening'
  | 'thinking'
  | 'speaking'
  /** The conversation is blocked on a decision on this phone. */
  | 'approval'
  | 'ended';

export interface Line {
  /** Growing id, so a list can track lines and the screen can keep the newest in view. */
  id: number;
  role: 'user' | 'assistant';
  text: string;
}

/** What the recogniser has of the sentence being spoken: `text` it is sure of, `tail` the words it
    may still change. */
export interface Heard {
  text: string;
  tail: string;
}

/** The approval the conversation waits on, as the daemon asked it: answered on this phone, in the
    voice screen, never by voice. */
export interface VoiceAsk {
  id: string;
  kind: string;
  target?: string;
  tool?: string;
  secret?: string;
  /** The model's words about the call: data, shown beside the question, never in it. */
  args?: string;
  options: ApprovalOption[];
}

export interface SessionState {
  phase: Phase;
  lines: Line[];
  /** Why the session ended, when it ended other than by the user's own tap; null otherwise. */
  endedBecause: string | null;
  /** The last tool that finished, shown while the model works. */
  tool: string | null;
  /** The user's sentence as far as it has been heard, until it is committed as a line. */
  heard: Heard | null;
  /** The voice's own open approval, until it is answered (here or on another device). */
  ask: VoiceAsk | null;
  // Inputs the phase is derived from.
  confirmed: boolean;
  daemonApproval: boolean;
  playing: boolean;
  voice: boolean;
  /** The user stopped talking and nothing has answered yet. */
  awaiting: boolean;
  nextLine: number;
}

export type SessionEvent =
  | { t: 'daemon'; state: string }
  | { t: 'playing'; on: boolean }
  | { t: 'voice'; on: boolean }
  | { t: 'interrupt' }
  | { t: 'tool'; name: string; ok: boolean }
  | { t: 'said'; role: string; text: string }
  | { t: 'heard'; text: string; tail: string }
  | { t: 'ask'; ask: VoiceAsk }
  | { t: 'answered'; id: string }
  /** The user has been waiting a long time for an answer that is not coming; stop saying so. */
  | { t: 'settle' }
  | { t: 'end'; because?: string };

/** The newest lines kept; the screen shows far fewer, and a long call must not grow without bound. */
export const MAX_LINES = 40;

export const INITIAL: SessionState = {
  phase: 'connecting',
  lines: [],
  endedBecause: null,
  tool: null,
  heard: null,
  ask: null,
  confirmed: false,
  daemonApproval: false,
  playing: false,
  voice: false,
  awaiting: false,
  nextLine: 1,
};

function phaseOf(s: SessionState): Phase {
  if (s.phase === 'ended') return 'ended';
  if (!s.confirmed) return 'connecting';
  if (s.daemonApproval) return 'approval';
  if (s.playing) return 'speaking';
  if (s.voice) return 'listening';
  return s.awaiting ? 'thinking' : 'listening';
}

function settle(s: SessionState): SessionState {
  const phase = phaseOf(s);
  return phase === s.phase ? s : { ...s, phase };
}

export function reduceSession(s: SessionState, e: SessionEvent): SessionState {
  if (s.phase === 'ended') return s;
  switch (e.t) {
    case 'daemon':
      switch (e.state) {
        case 'listening':
          return settle({ ...s, confirmed: true, daemonApproval: false });
        case 'approval':
          return settle({ ...s, confirmed: true, daemonApproval: true });
        case 'thinking':
          // The decision is made and the model has it. What follows is this device's to show:
          // speaking when speech plays, listening again once nothing has come for a while.
          return settle({ ...s, daemonApproval: false, awaiting: !s.playing });
        case 'idle':
          return { ...s, phase: 'ended' };
        default:
          return s; // a state a later daemon adds is not one this app knows how to show
      }
    case 'playing':
      // Speech starting answers whatever was awaited, and ends an approval's wait: the daemon does
      // not repeat "listening" when the answer was a refusal that the model then talks about.
      return settle({
        ...s,
        playing: e.on,
        awaiting: false,
        daemonApproval: e.on ? false : s.daemonApproval,
      });
    case 'voice':
      // Falling silent hands the turn over. Starting again takes it back.
      return settle({ ...s, voice: e.on, awaiting: e.on ? false : s.voice ? true : s.awaiting });
    case 'interrupt':
      return settle({ ...s, playing: false, awaiting: false });
    case 'tool':
      return settle({ ...s, tool: e.name, awaiting: !s.playing });
    case 'said': {
      if (e.role !== 'user' && e.role !== 'assistant') return s;
      const line: Line = { id: s.nextLine, role: e.role, text: e.text };
      const lines = [...s.lines, line].slice(-MAX_LINES);
      // The user's committed line replaces what was being heard of it.
      const heard = e.role === 'user' ? null : s.heard;
      return { ...s, lines, heard, nextLine: s.nextLine + 1 };
    }
    case 'heard':
      return { ...s, heard: e.text || e.tail ? { text: e.text, tail: e.tail } : null };
    case 'ask':
      return s.ask?.id === e.ask.id ? s : { ...s, ask: e.ask };
    case 'answered':
      return s.ask?.id === e.id ? { ...s, ask: null } : s;
    case 'settle':
      return settle({ ...s, awaiting: false });
    case 'end':
      return { ...s, phase: 'ended', endedBecause: e.because ?? null };
  }
}
