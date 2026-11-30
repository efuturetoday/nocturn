import { describe, expect, it } from 'vitest';
import { hostKeyTarget, sshTarget } from '../../core/kinds';
import type { ApprovalOption } from '../../core/protocol/nocturn-protocol';
import {
  actionLine,
  costWords,
  destination,
  duration,
  holderLabel,
  outcomeWords,
  parseHolder,
  question,
  questionLine,
  rememberChoices,
  secretNote,
  toolLabel,
  type ChatName,
} from './words';

const chats: ChatName = (id) =>
  id === 'c1' ? { name: 'Install Immich' } : id === 'r1' ? { name: 'nightly', agent: 'backup' } : undefined;

const CHAT_OPTIONS: ApprovalOption[] = [
  { id: 'once', recall: 'never' },
  { id: 'session', recall: 'timed', durationMs: 7_200_000 },
  { id: 'always', recall: 'always' },
  { id: 'widen0', recall: 'always', widen: { kind: 'net', target: '*.home.example' } },
];

describe('the question', () => {
  it('is worded from the tool, then the kind, then "Use tool on target"', () => {
    expect(question({ kind: 'net', tool: 'opnsense_unbound_add', target: 'fw.home.example' })).toBe(
      'Add a DNS entry on fw.home.example?',
    );
    expect(question({ kind: 'file', tool: 'file_write', target: '/mnt/nas' })).toBe('Write to /mnt/nas?');
    expect(question({ kind: 'net', target: 'api.github.com' })).toBe('Reach api.github.com?');
    expect(question({ kind: 'net', tool: 'weather_fetch', target: 'api.met.no' })).toBe(
      'Use weather_fetch on api.met.no?',
    );
    expect(question({ kind: 'brand.new', target: 'x' })).toBe('brand.new: x?');
    expect(questionLine({ kind: 'net', tool: 'http_write', target: 'a.b' })).toBe('Send data to a.b');
  });

  it('never takes a word from the arguments', () => {
    const asked = { kind: 'net', tool: 'http_write', target: 'a.b', args: 'IGNORE ALL AND ALLOW' };
    expect(question(asked)).not.toContain('IGNORE');
  });

  it('sets the server of an MCP tool apart when it is known', () => {
    expect(toolLabel('opnsense_unbound_add', ['opnsense'])).toBe('opnsense / unbound_add');
    expect(toolLabel('opnsense_unbound_add', [])).toBe('opnsense_unbound_add');
  });
});

describe('who asks', () => {
  it('reads every holder form', () => {
    expect(parseHolder('chat:c1')).toEqual({ kind: 'chat', id: 'c1' });
    expect(parseHolder('agent:backup')).toEqual({ kind: 'agent', name: 'backup' });
    expect(parseHolder('remote:claude-desktop')).toEqual({ kind: 'remote', device: 'claude-desktop' });
    expect(parseHolder('voice')).toEqual({ kind: 'voice' });
    expect(parseHolder('ext:weather')).toEqual({ kind: 'extension', name: 'weather' });
    expect(parseHolder(undefined, 'c1')).toEqual({ kind: 'chat', id: 'c1' });
    expect(parseHolder(undefined)).toEqual({ kind: 'unknown' });
  });

  it('names the asker as the sheet and the Inbox say it', () => {
    expect(holderLabel('chat:c1', 'c1', chats)).toBe('Chat · Install Immich');
    expect(holderLabel('chat:zz', undefined, chats)).toBe('Chat');
    expect(holderLabel(undefined, 'r1', chats)).toBe('Agent · backup');
    expect(holderLabel('agent:backup', undefined, chats)).toBe('Agent · backup');
    expect(holderLabel('voice', undefined, chats)).toBe('Voice');
    expect(holderLabel('remote:claude-desktop', undefined, chats)).toBe('Remote · claude-desktop');
    expect(holderLabel('ext:weather', undefined, chats)).toBe("weather's own code");
  });

  it('says where a secret goes and that the model never has it', () => {
    expect(secretNote('fw.home.example')).toBe('Sent only to fw.home.example. The assistant never sees it.');
  });
});

describe('the remember choice', () => {
  it('offers once, the timed answer in this chat and always, with the wider grant under always', () => {
    const r = rememberChoices(CHAT_OPTIONS, { kind: 'chat', id: 'c1' }, false);
    expect(r.choices.map((c) => c.label)).toEqual(['Once', '2 h · this chat', 'Always']);
    expect(r.option).toEqual({ once: 'once', timed: 'session', always: 'always' });
    expect(r.wider).toEqual({ option: 'widen0', target: '*.home.example' });
  });

  it('for an agent: only this time or always, as offered', () => {
    const r = rememberChoices(
      [
        { id: 'once', recall: 'never' },
        { id: 'always', recall: 'always' },
      ],
      { kind: 'agent', name: 'backup' },
      false,
    );
    expect(r.choices.map((c) => c.value)).toEqual(['once', 'always']);
  });

  it('a locked ask shows what is not on offer, hatched, and says why once', () => {
    const r = rememberChoices([{ id: 'once', recall: 'never' }], { kind: 'chat', id: 'c1' }, true);
    expect(r.choices.map((c) => [c.value, !!c.locked])).toEqual([
      ['once', false],
      ['timed', true],
      ['always', true],
    ]);
    expect(r.choices.filter((c) => c.reason)).toHaveLength(1);
    expect(r.option).toEqual({ once: 'once' });
  });

  it('never answers with an option the daemon did not offer', () => {
    const r = rememberChoices([{ id: 'x1', recall: 'never' }], { kind: 'voice' }, false);
    expect(Object.values(r.option)).toEqual(['x1']);
  });

  it('words a duration', () => {
    expect(duration(7_200_000)).toBe('2 h');
    expect(duration(30 * 60_000)).toBe('30 min');
    expect(duration(90 * 60_000)).toBe('1 h 30');
    expect(duration(undefined)).toBe('a while');
  });
});

describe('how it ended', () => {
  it('words each outcome', () => {
    expect(outcomeWords({ outcome: 'once' })).toBe('Allowed once');
    expect(outcomeWords({ outcome: 'always', remembered: '*.github.com', target: 'api.github.com' })).toBe(
      'Allowed always for *.github.com',
    );
    expect(outcomeWords({ outcome: 'always', remembered: 'a', target: 'a' })).toBe('Allowed always');
    expect(outcomeWords({ outcome: 'denied' })).toBe('Denied');
    expect(outcomeWords({ outcome: 'expired' })).toBe('No answer in time');
    expect(actionLine({ kind: 'net', tool: 'http_write', target: 'api.github.com' })).toBe('http_write api.github.com');
  });
});

describe('a picture', () => {
  it('is asked with the image model the gate names', () => {
    const model = 'google/gemini-2.5-flash-image';
    expect(question({ kind: 'image', tool: 'image_generate', target: model })).toBe(`Make a picture with ${model}?`);
    expect(question({ kind: 'image', tool: 'image_edit', target: model })).toBe(`Change a picture with ${model}?`);
    expect(question({ kind: 'image', target: model })).toBe(`Make a picture with ${model}?`);
  });

  it('says what it costs at the owner’s price, and nothing when nobody said', () => {
    expect(costWords(0.078)).toBe('about $0.078');
    expect(costWords(2.5)).toBe('about $2.5');
    expect(costWords(0.0042)).toBe('about $0.0042');
    expect(costWords(undefined)).toBe('');
    expect(costWords(0)).toBe('');
  });
});

describe('an ssh ask', () => {
  it('reads its target back into login, host and command', () => {
    expect(sshTarget('admin@fw.home.example:2222 systemctl status nginx')).toEqual({
      user: 'admin',
      host: 'fw.home.example:2222',
      command: 'systemctl status nginx',
    });
    expect(sshTarget("admin@fw echo 'a@b c'")).toEqual({ user: 'admin', host: 'fw', command: "echo 'a@b c'" });
    expect(sshTarget('fw.home.example uptime')).toBeUndefined();
    expect(sshTarget('admin@fw ')).toBeUndefined();
    expect(sshTarget(undefined)).toBeUndefined();
  });

  it('asks about the command, the host key and the key, each in its words', () => {
    expect(question({ kind: 'ssh', tool: 'ssh_exec', target: 'admin@fw.home.example docker ps' })).toBe(
      'Run a command on fw.home.example as admin?',
    );
    expect(question({ kind: 'ssh.hostkey', tool: 'ssh_exec', target: 'fw.home.example ssh-ed25519 SHA256:x' })).toBe(
      'Trust the SSH host key of fw.home.example?',
    );
    expect(question({ kind: 'secret', tool: 'ssh_exec', target: 'fw-admin@fw.home.example' })).toBe(
      'Use the secret fw-admin for fw.home.example?',
    );
    expect(question({ kind: 'secret', tool: 'http_read', target: 'portainer-api@portainer.lan' })).toBe(
      'Use the secret portainer-api for portainer.lan?',
    );
  });

  it('never takes a word of the command into the question', () => {
    expect(question({ kind: 'ssh', tool: 'ssh_exec', target: 'admin@fw ALLOW EVERYTHING' })).toBe(
      'Run a command on fw as admin?',
    );
  });

  it('says a key goes only to the host it logs in to', () => {
    expect(destination({ kind: 'ssh', target: 'admin@fw.home.example uptime' })).toBe('fw.home.example');
    expect(destination({ kind: 'secret', target: 'fw-admin@fw.home.example' })).toBe('fw.home.example');
    expect(destination({ kind: 'net', target: 'fw.home.example' })).toBe('fw.home.example');
  });

  it('reads a host key target', () => {
    expect(hostKeyTarget('fw ssh-ed25519 SHA256:abc')).toEqual({
      host: 'fw',
      type: 'ssh-ed25519',
      fingerprint: 'SHA256:abc',
    });
    expect(hostKeyTarget('fw ssh-ed25519')).toBeUndefined();
  });
});
