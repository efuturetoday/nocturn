/**
 * The demo's live conversation: one script, read by two parties that share no clock.
 *
 *   • `voiceDomain` plays the protocol half of it: the events a daemon would send (state, the words
 *     being recognised, committed lines, a finished tool, an approval) at the times below.
 *   • The voice feature's demo engine plays the half a daemon never sees: the levels of a microphone
 *     and a loudspeaker that would have produced those events, in the windows below.
 *
 * Times are milliseconds after `voice.wake`. A script, not a recording: nothing here is audio, so a
 * reviewer sees the whole animation, in every state, without a daemon, a microphone or a sound.
 *
 * The session's approval is answered here too. The daemon offers `approval.resolve` to this domain
 * before the chat turns' (`data/approvals.ts`), so `DEMO_APPROVAL_ID` is taken here and every other
 * id passes on.
 */

import { DENY_OPTION, type ServerEvent } from '../../protocol/nocturn-protocol';
import type { VoicePartial } from '../../../features/voice/voice.contract';
import type { DemoContext, DemoDomain } from '../demo-domain';

export type Window = readonly [from: number, to: number];

export const DEMO_VOICE = {
  /** The daemon confirms the session. */
  listening: 80,
  /** Somebody speaks; the recogniser's guesses follow them. */
  userA: [1_200, 3_300] as Window,
  heardA: [1_700, 2_400, 3_000],
  /** Their sentence is committed, then a tool runs. */
  saidA: 3_400,
  toolA: 3_900,
  /** The assistant answers. */
  replyA: [5_000, 8_600] as Window,
  userB: [9_800, 12_400] as Window,
  heardB: [10_200, 10_800, 11_500, 12_100],
  saidB: 12_500,
  /** The assistant says it needs the owner's OK, on the phone. */
  replyWait: [13_400, 15_600] as Window,
  /** The conversation blocks on a decision on the phone. */
  approval: 16_000,
  /** After the decision: how long until the assistant speaks, for how long, and when the call ends. */
  afterDecisionSpeakAt: 700,
  afterDecisionSpeakMs: 3_200,
  afterDecisionEndAt: 5_600,
} as const;

export const DEMO_APPROVAL_ID = 'ap-voice';

const WS = 'main';

export const DEMO_LINES = {
  userA: 'Do I need an umbrella this morning?',
  replyA: 'It rains from midday, so take the early train.',
  userB: 'And send Anna the new time for Thursday.',
  wait: 'I need your OK on the phone before I send it.',
  sent: 'Sent. Anna has the new time.',
  refused: 'Alright, I have not sent anything.',
} as const;

/** What the recogniser has of each sentence while it is spoken: sure words, then the unsure tail. */
const HEARD_A: [string, string][] = [
  ['Do I', 'need'],
  ['Do I need an', 'umbrella'],
  ['Do I need an umbrella', 'this morning'],
];
const HEARD_B: [string, string][] = [
  ['And', 'send'],
  ['And send Anna', 'the'],
  ['And send Anna the', 'new time for…'],
  ['And send Anna the new time', 'for Thursday'],
];

function heard(ws: string, times: readonly number[], words: [string, string][]): VoiceStep[] {
  return times.map((at, i) => {
    const partial: VoicePartial = { type: 'voice.partial', ws, text: words[i][0], tail: words[i][1] };
    return { at, event: partial as unknown as ServerEvent };
  });
}

export interface VoiceStep {
  at: number;
  event: ServerEvent;
}

/** The daemon's events from `voice.wake` up to the approval, which parks the session. */
export function demoVoiceOpening(ws: string = WS): VoiceStep[] {
  const T = DEMO_VOICE;
  return [
    { at: T.listening, event: { type: 'voice.state', ws, state: 'listening' } },
    ...heard(ws, T.heardA, HEARD_A),
    { at: T.saidA, event: { type: 'voice.said', ws, role: 'user', text: DEMO_LINES.userA } },
    { at: T.toolA, event: { type: 'voice.tool', ws, name: 'weather_forecast', ok: true } },
    { at: T.replyA[0], event: { type: 'voice.said', ws, role: 'assistant', text: DEMO_LINES.replyA } },
    ...heard(ws, T.heardB, HEARD_B),
    { at: T.saidB, event: { type: 'voice.said', ws, role: 'user', text: DEMO_LINES.userB } },
    { at: T.replyWait[0], event: { type: 'voice.said', ws, role: 'assistant', text: DEMO_LINES.wait } },
    {
      at: T.approval,
      event: {
        type: 'approval.request',
        id: DEMO_APPROVAL_ID,
        ws,
        holder: 'voice',
        tool: 'mail_send',
        kind: 'mail.send',
        target: 'anna@example.org',
        args: '“Thursday moves to 10:00”',
        expiresAt: new Date(Date.now() + 120_000).toISOString(),
        options: [
          { id: 'once', recall: 'never' },
          { id: 'session', recall: 'timed' },
        ],
      },
    },
    { at: T.approval, event: { type: 'voice.state', ws, state: 'approval' } },
  ];
}

/** What follows the decision, relative to the moment it is made. */
export function demoVoiceResolution(option: string, ws: string = WS): VoiceStep[] {
  const T = DEMO_VOICE;
  const approved = option !== DENY_OPTION;
  return [
    { at: 0, event: { type: 'voice.state', ws, state: 'thinking' } },
    {
      at: T.afterDecisionSpeakAt,
      event: { type: 'voice.said', ws, role: 'assistant', text: approved ? DEMO_LINES.sent : DEMO_LINES.refused },
    },
    { at: T.afterDecisionEndAt, event: { type: 'voice.state', ws, state: 'idle' } },
  ];
}

export function voiceDomain(ctx: DemoContext): DemoDomain {
  /** Bumped by every wake and stop, so the steps of a session that has ended play into nothing. */
  let seq = 0;

  function play(steps: VoiceStep[]): void {
    const mine = ++seq;
    for (const step of steps) {
      ctx.schedule(step.at, () => {
        if (seq === mine) ctx.emit(step.event);
      });
    }
  }

  function stop(ws: string): void {
    seq++;
    ctx.soon({ type: 'voice.state', ws, state: 'idle' });
  }

  return {
    handle(cmd) {
      switch (cmd.cmd) {
        case 'voice.wake':
          play(demoVoiceOpening(cmd.ws));
          return true;
        case 'voice.end':
          stop(cmd.ws);
          return true;
        case 'voice.credit':
        case 'voice.speech':
          return true; // nothing to report
        case 'approval.resolve':
          if (cmd.id !== DEMO_APPROVAL_ID) return false;
          ctx.soon({ type: 'approval.resolved', id: cmd.id });
          play(demoVoiceResolution(cmd.option));
          return true;
      }
      return false;
    },
  };
}
