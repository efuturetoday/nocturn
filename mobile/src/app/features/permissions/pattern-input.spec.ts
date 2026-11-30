import { describe, expect, it } from 'vitest';
import { parsePatterns, splitEntries } from './pattern-input';

describe('the Add sheet text', () => {
  it('takes one host per line or a pasted list, dropping empty lines', () => {
    expect(splitEntries('a.cc\n\n b.cc ,c.cc;d.cc', 'host')).toEqual(['a.cc', 'b.cc', 'c.cc', 'd.cc']);
    expect(splitEntries('/a b/c\n/d', 'path')).toEqual(['/a b/c', '/d']);
  });

  it('says what a host covers, and a wildcard covers the bare domain too, as the daemon matches it', () => {
    const [a, b] = parsePatterns('api.github.com\n*.home.example', 'host');
    expect(a).toMatchObject({ pattern: 'api.github.com', status: 'ok', note: 'api.github.com: only this host' });
    expect(b.note).toBe('*.home.example: home.example and every subdomain of it');
  });

  it('reduces a URL to its host and says so', () => {
    const [l] = parsePatterns('https://User@API.GitHub.com:8443/x/y?q=1', 'host');
    expect(l.pattern).toBe('api.github.com');
    expect(l.note).toContain('reduced to its host');
  });

  it('marks invalid hosts with the reason', () => {
    const lines = parsePatterns('a..cc\nfoo.*.cc\n*.com\nbad!host', 'host');
    expect(lines.map((l) => l.status)).toEqual(['invalid', 'invalid', 'invalid', 'invalid']);
    expect(lines[0].pattern).toBe('');
    expect(lines[2].note).toContain('top-level');
  });

  it('marks repeats and what the node already has, and keeps the first', () => {
    const lines = parsePatterns('a.cc\nA.cc\nb.cc', 'host', ['b.cc']);
    expect(lines.map((l) => l.status)).toEqual(['ok', 'duplicate', 'existing']);
  });

  it('nothing typed is no lines, so nothing to send', () => {
    expect(parsePatterns('  \n \n', 'host')).toEqual([]);
  });

  it('checks paths, recipients and globs by their own rules', () => {
    expect(parsePatterns('/srv/data/**\nrelative\n/a/../b', 'path').map((l) => l.status)).toEqual([
      'ok',
      'invalid',
      'invalid',
    ]);
    expect(parsePatterns('*@home.example\nnobody', 'address').map((l) => l.status)).toEqual(['ok', 'invalid']);
    expect(parsePatterns('foo*', undefined)[0].note).toContain('matches');
  });
});

// The daemon names the mail target type "address" (permtree/target.go); the app keyed it "mail", so an
// address pattern went through as a glob and nothing was checked.
describe('an address pattern', () => {
  it('is checked under the name the daemon sends', () => {
    expect(parsePatterns('*@home.example\nnobody\nme@example.org', 'address').map((l) => l.status)).toEqual([
      'ok',
      'invalid',
      'ok',
    ]);
    expect(parsePatterns('nobody', 'address')[0].note).not.toContain('matches');
  });
});

describe('an ssh pattern', () => {
  const one = (raw: string) => parsePatterns(raw, 'ssh')[0];

  it('takes one per line, a host and a command, and says what it covers', () => {
    const lines = parsePatterns('fw.home.example docker ps *\nadmin@*.home.example systemctl status *', 'ssh');
    expect(lines.map((l) => l.status)).toEqual(['ok', 'ok']);
    expect(lines[0].note).toBe('docker ps with any arguments after it, on fw.home.example');
    expect(lines[1].note).toBe('systemctl status with any arguments after it, on admin at *.home.example');
    expect(one('fw.home.example:2222 uptime').note).toBe('uptime, on fw.home.example:2222');
    expect(one('fw.home.example *').note).toContain('blank cheque');
    expect(one('*').note).toContain('blank cheque');
  });

  it('refuses what the daemon would never let match', () => {
    for (const raw of [
      'fw.home.example',
      'fw.home.example docker ps; rm *',
      'fw.home.example docker ps | sh',
      'fw.home.example echo $(id)',
      "fw.home.example echo 'open",
      '*:22 uptime',
      'fw.home.example:x uptime',
      '-x@fw uptime',
    ]) {
      expect(one(raw).status, raw).toBe('invalid');
    }
    expect(one("fw.home.example echo ';'").status).toBe('ok');
  });
});
