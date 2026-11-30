import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { DENY_OPTION } from '../../core/protocol/nocturn-protocol';
import type { Ask } from '../../core/services/approval.service';
import { HOLD_MS } from '../../shared/ui';
import { ApprovalSheet } from './approval-sheet';
import type { Who } from './words';

/** The cases the demo asks: a chat with a secret and a wider grant, an agent locked to ask without a
    secret, the voice, and a remote device. */
const CASES: Record<string, { ask: Ask; holder: string }> = {
  chat: {
    holder: 'Chat · Install Immich',
    ask: {
      id: 'a1',
      chatId: 'c1',
      holder: 'chat:c1',
      tool: 'opnsense_unbound_add',
      kind: 'net',
      target: 'fw.home.example',
      secret: 'opnsense-api',
      args: 'host=photos.home.example → 192.168.1.42',
      options: [
        { id: 'once', recall: 'never' },
        { id: 'session', recall: 'timed', durationMs: 7_200_000 },
        { id: 'always', recall: 'always' },
        { id: 'widen0', recall: 'always', widen: { kind: 'net', target: '*.home.example' } },
      ],
      at: 0,
    },
  },
  agent: {
    holder: 'Agent · backup',
    ask: {
      id: 'a2',
      holder: 'agent:backup',
      tool: 'file_write',
      kind: 'file',
      target: '/mnt/nas/backups',
      locked: true,
      options: [{ id: 'once', recall: 'never' }],
      at: 0,
    },
  },
  voice: {
    holder: 'Voice',
    ask: {
      id: 'a3',
      holder: 'voice',
      tool: 'http_write',
      kind: 'net',
      target: 'api.example.com',
      secret: 'example-key',
      options: [{ id: 'once', recall: 'never' }],
      at: 0,
    },
  },
  remote: {
    holder: 'Remote · claude-desktop',
    ask: {
      id: 'a4',
      holder: 'remote:claude-desktop',
      tool: 'mail_send',
      kind: 'mail.send',
      target: 'anna@example.org',
      options: [
        { id: 'once', recall: 'never' },
        { id: 'always', recall: 'always' },
      ],
      at: 0,
    },
  },
};

@Component({
  imports: [ApprovalSheet],
  template: `<app-approval-sheet
    [ask]="ask()"
    [index]="1"
    [total]="total()"
    [holder]="holder()"
    [offline]="offline()"
    (answer)="answers.push($event)"
    (later)="laters = laters + 1"
    (page)="pages.push($event)"
  />`,
})
class Host {
  ask = signal<Ask>(CASES['chat'].ask);
  holder = signal<Who>({ label: CASES['chat'].holder });
  total = signal(2);
  offline = signal(false);
  answers: string[] = [];
  pages: number[] = [];
  laters = 0;
}

function press(b: Element, type: string): void {
  const e = new Event(type, { bubbles: true, cancelable: true });
  Object.assign(e, { button: 0, pointerType: 'touch' });
  b.dispatchEvent(e);
}

function render(name = 'chat') {
  const f = TestBed.createComponent(Host);
  f.componentInstance.ask.set(CASES[name].ask);
  const [label, ident] = CASES[name].holder.split(' · ');
  f.componentInstance.holder.set(name === 'chat' ? { label: CASES[name].holder } : { label, ident });
  f.detectChanges();
  const el: HTMLElement = f.nativeElement;
  const facts = () =>
    Object.fromEntries(
      [...el.querySelectorAll('n-fact')].map((n) => [
        n.querySelector('.label')!.textContent!.trim(),
        n.querySelector('.value')!.textContent!.replace(/\s+/g, ' ').trim(),
      ]),
    );
  const hold = el.querySelector('n-hold-button button') as HTMLButtonElement;
  const deny = el.querySelector('n-answer button.deny') as HTMLButtonElement;
  const radio = (label: string) =>
    [...el.querySelectorAll('n-select button')].find((b) => b.textContent!.trim() === label) as HTMLButtonElement;
  return { f, el, facts, hold, deny, radio, host: f.componentInstance };
}

describe('the approval sheet', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  for (const [name, c] of Object.entries(CASES)) {
    it(`names who asks, the tool, the target and the secret: ${name}`, () => {
      const { el, facts } = render(name);
      expect(el.querySelector('.who .holder')!.textContent!.replace(/\s+/g, ' ').trim()).toBe(c.holder);
      const f = facts();
      expect(f['Tool']).toBe(c.ask.tool);
      expect(f['Target']).toBe(c.ask.target);
      if (c.ask.secret) {
        expect(f['Secret']).toContain(c.ask.secret);
        expect(f['Secret']).toContain(`Sent only to ${c.ask.target}. The assistant never sees it.`);
      } else {
        expect(f['Secret']).toBeUndefined();
      }
    });
  }

  it('asks the question in words and shows the request only as data', () => {
    const { el, facts } = render('chat');
    expect(el.querySelector('n-sheet .question')!.textContent).toBe('Add a DNS entry on fw.home.example?');
    expect(facts()['Request']).toContain('host=photos.home.example → 192.168.1.42');
    expect(el.querySelector('n-sheet .question')!.textContent).not.toContain('photos');
  });

  it('leads with the question; one quiet line under it says who asks, its LED the only colour', () => {
    const { el } = render('chat');
    const sheet = el.querySelector('n-sheet')!;
    expect(sheet.firstElementChild!.querySelector('h2.question')).not.toBeNull();
    expect(sheet.getAttribute('aria-label')).toBe('Add a DNS entry on fw.home.example?');
    // Its own head, in the sheet's head (it stays while the facts scroll); no title of the sheet's.
    expect(sheet.querySelector('.head .title')).toBeNull();
    expect(sheet.querySelector('.head .who')).not.toBeNull();
    expect(el.querySelector('.who n-led')!.classList).toContain('ask');
  });

  it('counts the queue as a readout and pages through it', () => {
    const { el, f, host } = render('chat');
    expect(el.querySelector('.who .count')!.textContent).toBe('1 of 2');
    const prev = el.querySelector('[aria-label="Previous question"]') as HTMLButtonElement;
    const next = el.querySelector('[aria-label="Next question"]') as HTMLButtonElement;
    expect(prev.disabled).toBe(true);
    next.click();
    expect(host.pages).toEqual([1]);
    host.total.set(1);
    f.detectChanges();
    expect(el.querySelector('.who .count')).toBeNull();
    expect(el.querySelector('.pager')).toBeNull();
  });

  it('allows only after the whole hold, with the lit remember choice, and letting go early commits nothing', () => {
    const { hold, host, f, radio } = render('chat');
    press(hold, 'pointerdown');
    vi.advanceTimersByTime(HOLD_MS / 2);
    press(hold, 'pointerup');
    vi.advanceTimersByTime(HOLD_MS * 2);
    expect(host.answers).toEqual([]);

    radio('2 h · this chat').click();
    f.detectChanges();
    press(hold, 'pointerdown');
    vi.advanceTimersByTime(HOLD_MS - 1);
    expect(host.answers).toEqual([]);
    vi.advanceTimersByTime(1);
    expect(host.answers).toEqual(['session']);
  });

  it('starts at once, the answer that remembers least', () => {
    const { hold, host } = render('chat');
    press(hold, 'pointerdown');
    vi.advanceTimersByTime(HOLD_MS);
    expect(host.answers).toEqual(['once']);
  });

  it('offers the wider grant as a line under Always, never as an answer of its own', () => {
    const { el, f, hold, host, radio } = render('chat');
    expect(el.querySelector('n-options')).toBeNull();
    radio('Always').click();
    f.detectChanges();
    const wider = [...el.querySelectorAll('n-options button')].find((b) => b.textContent!.includes('*.home.example'))!;
    (wider as HTMLButtonElement).click();
    f.detectChanges();
    press(hold, 'pointerdown');
    vi.advanceTimersByTime(HOLD_MS);
    expect(host.answers).toEqual(['widen0']);
  });

  it('a locked ask shows remembering hatched, with why, and answers once', () => {
    const { el, radio, hold, host } = render('agent');
    expect(radio('Always').disabled).toBe(true);
    expect(el.querySelector('n-select .reason')!.textContent).toContain('locked');
    press(hold, 'pointerdown');
    vi.advanceTimersByTime(HOLD_MS);
    expect(host.answers).toEqual(['once']);
  });

  it('Deny is a tap, and refuses with the reserved option', () => {
    const { deny, host } = render('chat');
    deny.click();
    expect(host.answers).toEqual([DENY_OPTION]);
  });

  it('Later puts it aside', () => {
    const { el, host } = render('chat');
    (el.querySelector('.top .later') as HTMLButtonElement).click();
    expect(host.laters).toBe(1);
  });

  it('shows an ssh command as host, login and code, and where its key goes', () => {
    const { el, f, host, facts } = render('chat');
    host.ask.set({
      id: 's1',
      holder: 'chat:c1',
      tool: 'ssh_exec',
      kind: 'ssh',
      target: "admin@fw.home.example docker ps --format '{{.Names}}'",
      secret: 'fw-admin',
      options: [
        { id: 'once', recall: 'never' },
        { id: 'always', recall: 'always' },
        { id: 'widen0', recall: 'always', widen: { kind: 'ssh', target: 'admin@fw.home.example docker ps *' } },
      ],
      at: 0,
    });
    f.detectChanges();
    expect(el.querySelector('n-sheet .question')!.textContent).toBe('Run a command on fw.home.example as admin?');
    const got = facts();
    expect(got['Host']).toBe('fw.home.example');
    expect(got['User']).toBe('admin');
    expect(got['Command']).toBe("docker ps --format '{{.Names}}'");
    expect(el.querySelector('n-fact code.command')).not.toBeNull();
    expect(got['Key']).toContain('fw-admin');
    expect(got['Key']).toContain('Sent only to fw.home.example. The assistant never sees it.');
    expect(got['Target']).toBeUndefined();
  });

  it('asks to trust a host key by its fingerprint, and remembering is no choice there', () => {
    const { el, f, host, facts, hold } = render('chat');
    host.ask.set({
      id: 'h1',
      holder: 'chat:c1',
      tool: 'ssh_exec',
      kind: 'ssh.hostkey',
      target: 'fw.home.example ssh-ed25519 SHA256:q3b7Xk2mVt9yZ1pL0cRw8nE4uHfJ6sAa5dGiTo7BxKe',
      options: [{ id: 'once', recall: 'never' }],
      at: 0,
    });
    f.detectChanges();
    expect(el.querySelector('n-sheet .question')!.textContent).toBe('Trust the SSH host key of fw.home.example?');
    const got = facts();
    expect(got['Fingerprint']).toContain('SHA256:q3b7Xk2mVt9yZ1pL0cRw8nE4uHfJ6sAa5dGiTo7BxKe');
    expect(got['Key type']).toBe('ssh-ed25519');
    expect(el.querySelector('n-select')).toBeNull();
    expect(el.querySelector('.where')!.textContent).toContain('A changed key is refused');
    // where the trusted keys are removed: the built-in SSH extension's page, not Settings
    expect(el.querySelector('.where')!.textContent).toContain('under Extensions › SSH');
    press(hold, 'pointerdown');
    vi.advanceTimersByTime(HOLD_MS);
    expect(host.answers).toEqual(['once']);
  });

  it('offline, both answers wait and say why', () => {
    const { el, f, host, deny, hold } = render('chat');
    host.offline.set(true);
    f.detectChanges();
    expect(deny.disabled).toBe(true);
    expect(hold.disabled).toBe(true);
    expect(el.querySelector('.offline')!.textContent).toContain('No connection');
  });
});
