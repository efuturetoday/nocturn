import { computed, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApprovalService } from '../../core/services/approval.service';
import { ConnectionService } from '../../core/services/connection.service';
import { WorkspaceService } from '../../core/services/workspace.service';
import { HOLD_MS } from '../../shared/ui';
import { VoiceScreenComponent } from './voice-screen';
import { VoiceService } from './voice.service';
import type { Heard, Line, Phase, VoiceAsk } from './session-state';

const ASK: VoiceAsk = {
  id: 'ap-voice',
  kind: 'mail.send',
  target: 'anna@example.org',
  tool: 'mail_send',
  args: '“Thursday moves to 10:00”',
  options: [
    { id: 'session', recall: 'timed' },
    { id: 'once', recall: 'never' },
  ],
};

/** The service as the screen sees it: signals to set, calls to count. */
function fakeVoice() {
  const phase = signal<Phase>('listening');
  const lines = signal<Line[]>([]);
  const heard = signal<Heard | null>(null);
  const ask = signal<VoiceAsk | null>(null);
  const active = signal(true);
  const failure = signal<string | null>(null);
  const muted = signal(false);
  return {
    phase,
    lines,
    heard,
    ask,
    active,
    failure,
    muted,
    open: computed(() => active() || failure() !== null),
    levels: { mic: 0.5, out: 0 },
    windowLevel: vi.fn(() => 0.5),
    stop: vi.fn(() => active.set(false)),
    dismiss: vi.fn(() => failure.set(null)),
    start: vi.fn(async () => undefined),
    toggleMute: vi.fn(() => muted.update((m) => !m)),
    answer: vi.fn(),
  };
}

describe('the voice screen', () => {
  let voice: ReturnType<typeof fakeVoice>;
  const connected = signal(true);
  const pending = signal<{ id: string }[]>([]);

  beforeEach(() => {
    vi.useFakeTimers();
    // jsdom draws nothing; the scope gives up quietly without a context.
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(null);
    voice = fakeVoice();
    connected.set(true);
    pending.set([]);
    TestBed.configureTestingModule({
      providers: [
        { provide: VoiceService, useValue: voice },
        { provide: ConnectionService, useValue: { connected } },
        { provide: WorkspaceService, useValue: { activeTitle: signal('Homelab') } },
        { provide: ApprovalService, useValue: { pending } },
      ],
    });
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  function render() {
    const f = TestBed.createComponent(VoiceScreenComponent);
    f.detectChanges();
    const el = f.nativeElement as HTMLElement;
    const text = (sel: string) => el.querySelector(sel)?.textContent?.replace(/\s+/g, ' ').trim() ?? null;
    return { f, el, text };
  }

  it('listening: the readout, the trace, the meter, the words being heard and three keys', () => {
    voice.lines.set([{ id: 1, role: 'assistant', text: 'It rains from midday, so take the early train.' }]);
    voice.heard.set({ text: 'And send Anna the', tail: 'new time for…' });
    const { el, text } = render();
    expect(text('.sub')).toBe('Homelab · asks on this phone, never by voice');
    expect(text('.readout .state')).toBe('Listening');
    expect(el.querySelector('.square')!.classList).toContain('blink');
    expect(el.querySelector('n-scope')).not.toBeNull();
    expect(el.querySelector('n-meter')).not.toBeNull();
    expect(text('.line.heard')).toBe('And send Anna the new time for…');
    expect(text('.line.heard .tail')).toBe('new time for…');
    expect(el.querySelector('.line.heard .caret')).not.toBeNull();
    expect([...el.querySelectorAll('.keys button')].map((b) => b.textContent!.trim())).toEqual(['Mute', 'Type', 'End']);
    expect(el.querySelector('.ask')).toBeNull();
  });

  it('reads the level in decibels from the service', () => {
    const { f, text } = render();
    vi.advanceTimersByTime(100);
    f.detectChanges();
    expect(text('.readout .level')).toBe('mic · −30 dB');
  });

  it('waiting: the trace is held, the question is a card, and the assistant’s last word stays', () => {
    voice.lines.set([
      { id: 1, role: 'user', text: 'And send Anna the new time for Thursday.' },
      { id: 2, role: 'assistant', text: 'I need your OK on the phone before I send it.' },
    ]);
    voice.phase.set('approval');
    voice.ask.set(ASK);
    const { el, text } = render();
    expect(text('.readout .state')).toBe('Waiting for your approval');
    expect(text('.readout .level')).toBe('held');
    expect(el.querySelector('n-scope')!.classList).toContain('held');
    expect(el.querySelector('n-meter')).toBeNull();
    expect(text('.ask .q')).toBe('Send a mail to anna@example.org?');
    expect(text('.ask .qm')).toBe('Voice · mail_send · “Thursday moves to 10:00”');
    expect([...el.querySelectorAll('.line')].map((l) => l.textContent!.trim())).toEqual([
      'I need your OK on the phone before I send it.',
    ]);
    expect(text('.sub')).toBe('Homelab');
  });

  it('Deny is a tap; Allow commits only after the whole hold', () => {
    voice.phase.set('approval');
    voice.ask.set(ASK);
    const { el } = render();
    (el.querySelector('.ask n-answer button.deny') as HTMLButtonElement).click();
    expect(voice.answer).toHaveBeenCalledWith(false);

    const hold = el.querySelector('n-hold-button button') as HTMLButtonElement;
    const down = new Event('pointerdown', { bubbles: true, cancelable: true });
    Object.assign(down, { button: 0, pointerType: 'touch' });
    hold.dispatchEvent(down);
    vi.advanceTimersByTime(HOLD_MS - 1);
    expect(voice.answer).not.toHaveBeenCalledWith(true);
    vi.advanceTimersByTime(1);
    expect(voice.answer).toHaveBeenCalledWith(true);
  });

  it('rises above the approval layer only while its own question is the only one open', () => {
    voice.phase.set('approval');
    voice.ask.set(ASK);
    pending.set([{ id: 'ap-voice' }]);
    const { f, el } = render();
    expect(el.querySelector('.voice')!.classList).toContain('above');
    pending.set([{ id: 'ap-voice' }, { id: 'ap-chat' }]);
    f.detectChanges();
    expect(el.querySelector('.voice')!.classList).not.toContain('above');
  });

  it('thinking and speaking name themselves; speaking reads the loudspeaker', () => {
    voice.phase.set('speaking');
    const { f, text } = render();
    expect(text('.readout .state')).toBe('Speaking');
    expect(text('.readout .level')).toMatch(/^out · /);
    voice.phase.set('thinking');
    f.detectChanges();
    expect(text('.readout .state')).toBe('Thinking');
  });

  it('mute is a lit key and says so in the readout', () => {
    const { f, el, text } = render();
    const mute = el.querySelector('.keys button') as HTMLButtonElement;
    mute.click();
    f.detectChanges();
    expect(voice.toggleMute).toHaveBeenCalled();
    expect(mute.getAttribute('aria-pressed')).toBe('true');
    expect(mute.classList).toContain('lit');
    expect(text('.readout .state')).toBe('Muted');
    expect(text('.readout .level')).toBe('mic · off');
  });

  it('back and END end the call, and the screen goes', () => {
    const { f, el } = render();
    (el.querySelector('.keys button:last-child') as HTMLButtonElement).click();
    expect(voice.stop).toHaveBeenCalled();
    f.detectChanges();
    expect(el.querySelector('.voice')).toBeNull();
  });

  it('an empty transcript says how it fills; connecting shows the skeleton', () => {
    const { f, el } = render();
    expect(el.querySelector('n-state')!.textContent).toContain('Nothing said yet');
    voice.phase.set('connecting');
    f.detectChanges();
    expect(el.querySelector('n-state [role="progressbar"]')).not.toBeNull();
  });

  it('a failure is an error block with a retry, and offline adds the strip', () => {
    voice.active.set(false);
    voice.failure.set('The connection was lost.');
    connected.set(false);
    const { el, text } = render();
    expect(el.querySelector('n-strip')).not.toBeNull();
    expect(text('n-state')).toContain('The connection was lost.');
    (el.querySelector('n-state button') as HTMLButtonElement).click();
    expect(voice.dismiss).toHaveBeenCalled();
    expect(voice.start).toHaveBeenCalled();
  });
});
