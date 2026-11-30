import { describe, expect, it } from 'vitest';
import type { SSHHost, SSHKey } from '../../../core/protocol/nocturn-protocol';
import { hostOf, hostSub, looksLikeKey, parseHosts, sshHostRows, validHost } from './ssh';

const KEY: SSHKey = {
  alias: 'vault/nas-admin',
  source: 'vault',
  logins: ['admin@nas.home.example:2222', 'root@fw.home.example:22'],
};
const TRUSTED: SSHHost = {
  host: 'nas.home.example:2222',
  type: 'ssh-ed25519',
  fingerprint: 'SHA256:abc',
  added: '2026-11-27T10:00:00Z',
};
const OTHER: SSHHost = {
  host: 'old.home.example',
  type: 'ssh-rsa',
  fingerprint: 'SHA256:def',
  added: '2026-11-01T10:00:00Z',
};

describe('the SSH extension’s hosts', () => {
  it('are the keys’ logins and the trusted host keys, by host', () => {
    const rows = sshHostRows([KEY], [TRUSTED, OTHER]);
    expect(rows.map((r) => r.host)).toEqual(['fw.home.example', 'nas.home.example:2222', 'old.home.example']);
    expect(rows[1].trusted).toBe(TRUSTED);
    expect(rows[1].logins.map((l) => l.user)).toEqual(['admin']);
    expect(rows[0].trusted).toBeUndefined();
    expect(rows[2].logins).toEqual([]);
  });

  it('say who logs in with which key, and how the host key stands', () => {
    const [fw, nas, old] = sshHostRows([KEY], [TRUSTED, OTHER]);
    const age = () => '3 d ago';
    expect(hostSub(nas, age)).toBe('admin · vault/nas-admin · ssh-ed25519 SHA256:abc · trusted 3 d ago');
    expect(hostSub(fw, age)).toBe('root · vault/nas-admin · host key asked at the first command');
    expect(hostSub(old, age)).toContain('no key logs in here');
  });

  it('name a host without its login or the default port', () => {
    expect(hostOf('admin@nas.home.example:22')).toBe('nas.home.example');
    expect(hostOf('nas.home.example:2222')).toBe('nas.home.example:2222');
  });
});

describe('a new SSH key', () => {
  it('takes hosts separated by commas or spaces, each a name or an address with a port', () => {
    expect(parseHosts('nas.home.example, fw:2222  10.0.0.2')).toEqual(['nas.home.example', 'fw:2222', '10.0.0.2']);
    expect(['nas.home.example', 'fw:2222', '[::1]:22', '10.0.0.2'].every(validHost)).toBe(true);
    expect(['admin@nas', 'https://x', 'a b', ''].some(validHost)).toBe(false);
  });

  it('wants a private key from its BEGIN line to its END line', () => {
    expect(looksLikeKey('-----BEGIN OPENSSH PRIVATE KEY-----\nabc\n-----END OPENSSH PRIVATE KEY-----\n')).toBe(true);
    expect(looksLikeKey('ssh-ed25519 AAAA… me@host')).toBe(false);
  });
});
