import { describe, it, expect } from 'vitest';
import { DENY_OPTION, type ClientCommand, type ServerEvent } from '../../protocol/nocturn-protocol';
import { DemoDaemon, type DemoHost } from '../demo-daemon';
import { DEMO_APPROVAL_ID, DEMO_LINES } from './voice';

/** A virtual clock: scheduled callbacks run in time order up to a horizon, so a test can stop the
    session where it is parked (at the approval) and look. */
class Host implements DemoHost {
  readonly events: { at: number; event: ServerEvent }[] = [];
  private clock = 0;
  private order = 0;
  private queue: { at: number; seq: number; fn: () => void }[] = [];
  now(): number {
    return 0;
  }
  emit(event: ServerEvent): void {
    this.events.push({ at: this.clock, event });
  }
  schedule(delayMs: number, fn: () => void): void {
    this.queue.push({ at: this.clock + delayMs, seq: this.order++, fn });
  }
  runUntil(horizon: number): void {
    for (;;) {
      this.queue.sort((a, b) => a.at - b.at || a.seq - b.seq);
      if (!this.queue.length || this.queue[0].at > horizon) break;
      const next = this.queue.shift()!;
      this.clock = next.at;
      next.fn();
    }
    this.clock = horizon;
  }
  types(): string[] {
    return this.events.map((e) => e.event.type);
  }
}

function session(...cmds: ClientCommand[]): { host: Host; daemon: DemoDaemon } {
  const host = new Host();
  const daemon = new DemoDaemon(host);
  for (const c of cmds) daemon.handle(c);
  return { host, daemon };
}

const wake: ClientCommand = { cmd: 'voice.wake', ws: 'main' };

describe('the demo daemon’s live conversation', () => {
  it('confirms the session, commits the lines, runs a tool and parks at an approval', () => {
    const { host } = session(wake);
    host.runUntil(60_000);
    const states = host.events.flatMap((e) => (e.event.type === 'voice.state' ? [e.event.state] : []));
    expect(states).toEqual(['listening', 'approval']);
    const said = host.events.flatMap((e) => (e.event.type === 'voice.said' ? [e.event.role] : []));
    expect(said).toEqual(['user', 'assistant', 'user', 'assistant']);
    expect(host.types()).toContain('voice.partial');
    expect(host.types()).toContain('voice.tool');
    expect(host.types()).toContain('approval.request');
    // Nothing further happens by itself: the approval holds the session.
    expect(host.events.at(-1)?.event.type).toBe('voice.state');
  });

  it('raises the approval request as the voice’s own, in the shape every approval has', () => {
    const { host } = session(wake);
    host.runUntil(60_000);
    const req = host.events.map((e) => e.event).find((e) => e.type === 'approval.request');
    expect(req).toMatchObject({ id: DEMO_APPROVAL_ID, holder: 'voice', kind: 'mail.send', tool: 'mail_send' });
    expect(req && 'options' in req ? req.options.length : 0).toBeGreaterThan(0);
  });

  it('carries on after an allow, says so, and ends the session', () => {
    const { host, daemon } = session(wake);
    host.runUntil(20_000);
    daemon.handle({ cmd: 'approval.resolve', id: DEMO_APPROVAL_ID, option: 'once' });
    host.runUntil(60_000);
    const tail = host.events.map((e) => e.event).slice(-4);
    expect(tail.map((e) => e.type)).toEqual(['approval.resolved', 'voice.state', 'voice.said', 'voice.state']);
    expect(tail.find((e) => e.type === 'voice.said')).toMatchObject({ role: 'assistant', text: DEMO_LINES.sent });
    expect(tail.at(-1)).toMatchObject({ state: 'idle' });
  });

  it('says it did nothing after a refusal', () => {
    const { host, daemon } = session(wake);
    host.runUntil(20_000);
    daemon.handle({ cmd: 'approval.resolve', id: DEMO_APPROVAL_ID, option: DENY_OPTION });
    host.runUntil(60_000);
    const said = host.events.map((e) => e.event).filter((e) => e.type === 'voice.said');
    expect(said.at(-1)).toMatchObject({ text: DEMO_LINES.refused });
  });

  it('voice.end stops the script: nothing is played into a session that is over', () => {
    const { host, daemon } = session(wake);
    host.runUntil(2_000);
    daemon.handle({ cmd: 'voice.end', ws: 'main' });
    const before = host.events.length;
    host.runUntil(60_000);
    expect(host.events.slice(before).map((e) => e.event)).toEqual([{ type: 'voice.state', ws: 'main', state: 'idle' }]);
  });
});
