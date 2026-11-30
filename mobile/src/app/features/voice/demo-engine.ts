import { DEMO_VOICE, type Window } from '../../core/demo/data/voice';

/** What a microphone and a loudspeaker would be doing at one instant of the demo. */
export interface DemoSample {
  /** 0 to 1 loudness of the microphone. */
  mic: number;
  /** 0 to 1 loudness of the loudspeaker. */
  out: number;
  /** The phone's own voice detector would say somebody is talking. */
  voice: boolean;
  /** Speech is playing. */
  playing: boolean;
}

/** A quiet room: a little noise under the detector's threshold, never quite the same twice. */
function room(t: number): number {
  return 0.03 + 0.02 * Math.abs(Math.sin((t / 1000) * 2 * Math.PI * 1.7) * Math.sin((t / 1000) * 2 * Math.PI * 5.3));
}

/** Inside a window, with a short fade at each edge so a window does not start on a cliff. */
function fade(t: number, w: Window): number {
  if (t < w[0] || t >= w[1]) return 0;
  const edge = 120;
  return Math.min(1, (t - w[0]) / edge, (w[1] - t) / edge);
}

/** A pseudo-speech envelope: syllables at a few hertz riding a slower phrase, deterministic so the
    same moment of the script always looks the same. */
function speech(t: number): number {
  const syllable = 0.5 + 0.5 * Math.sin((t / 1000) * 2 * Math.PI * 3.3);
  const phrase = 0.6 + 0.4 * Math.sin((t / 1000) * 2 * Math.PI * 0.45 + 1.3);
  const jitter = 0.75 + 0.25 * Math.sin((t / 1000) * 2 * Math.PI * 7.9 + 0.4);
  return Math.min(1, 0.18 + 0.82 * syllable * phrase * jitter);
}

/**
 * The levels that go with the demo daemon's script (`core/demo/data/voice.ts`). The daemon plays the
 * events; this plays the sound that would have caused them, so the animation is seen in every state
 * without a microphone. After the approval is decided the script's remaining window is relative to
 * that moment, so the engine is told when it happens.
 */
export class DemoEngine {
  private decidedAt: number | null = null;

  /** The approval was answered at `t` ms into the session. */
  decided(t: number): void {
    this.decidedAt ??= t;
  }

  sample(t: number): DemoSample {
    const T = DEMO_VOICE;
    const user = Math.max(fade(t, T.userA), fade(t, T.userB));
    if (user > 0) return { mic: user * speech(t), out: 0, voice: true, playing: false };

    let reply = Math.max(fade(t, T.replyA), fade(t, T.replyWait));
    if (this.decidedAt !== null) {
      const from = this.decidedAt + T.afterDecisionSpeakAt;
      reply = Math.max(reply, fade(t, [from, from + T.afterDecisionSpeakMs]));
    }
    if (reply > 0) return { mic: room(t), out: reply * speech(t + 400), voice: false, playing: true };
    return { mic: room(t), out: 0, voice: false, playing: false };
  }
}
