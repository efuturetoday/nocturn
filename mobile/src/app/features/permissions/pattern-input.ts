/**
 * What the Add sheet of a permission node does with its text: one target pattern per line (a pasted
 * list works), each checked for the node's target type and described in one line of what it covers.
 * Pure: the sheet shows what `parsePatterns` returns and sends the `ok` ones.
 */

export type LineStatus = 'ok' | 'invalid' | 'duplicate' | 'existing';

export interface PatternLine {
  /** The line as typed. */
  raw: string;
  /** What would be stored (the host of a URL, lower-cased); '' for an invalid line. */
  pattern: string;
  status: LineStatus;
  /** One line: what it covers, or why it cannot be used. */
  note: string;
}

const LABEL = /^[a-z0-9_]([a-z0-9_-]*[a-z0-9_])?$/;

/** Split the text into lines worth looking at: trimmed, empty ones dropped, commas and spaces between
    entries on one line (a pasted list) treated as line ends for types that cannot contain them. */
export function splitEntries(text: string, type?: string): string[] {
  const pieces = type === 'path' || type === 'glob' || type === 'ssh' ? text.split(/\r?\n/) : text.split(/[\r\n,;\s]+/);
  return pieces.map((s) => s.trim()).filter(Boolean);
}

function hostOf(raw: string): { host: string; reduced: boolean } {
  let s = raw.trim();
  let reduced = false;
  const scheme = /^[a-z][a-z0-9+.-]*:\/\//i.exec(s);
  if (scheme) {
    s = s.slice(scheme[0].length);
    reduced = true;
  }
  const cut = s.search(/[/?#]/);
  if (cut >= 0) {
    s = s.slice(0, cut);
    reduced = true;
  }
  const at = s.lastIndexOf('@');
  if (at >= 0) {
    s = s.slice(at + 1);
    reduced = true;
  }
  const port = /:\d+$/.exec(s);
  if (port) {
    s = s.slice(0, port.index);
    reduced = true;
  }
  return { host: s.toLowerCase().replace(/\.$/, ''), reduced };
}

function checkHost(raw: string): Pick<PatternLine, 'pattern' | 'status' | 'note'> {
  const { host, reduced } = hostOf(raw);
  const bad = (note: string) => ({ pattern: '', status: 'invalid' as const, note });
  if (!host) return bad('No host in it.');
  if (host === '*') return { pattern: '*', status: 'ok', note: 'Every host: a blank cheque if allowed.' };
  if (/[\s\u0000-\u001f\u007f]/.test(host)) return bad('A host has no spaces.');
  const labels = host.split('.');
  const star = labels.indexOf('*');
  if (star > 0 || labels.slice(1).includes('*') || host.includes('**'))
    return bad('A * may only be the first label: *.example.com.');
  const rest = star === 0 ? labels.slice(1) : labels;
  if (star === 0 && rest.length < 2)
    return bad('*.com would cover a whole top-level domain. Name a domain: *.example.com.');
  for (const l of rest) {
    if (!l) return bad('An empty part between dots.');
    if (!LABEL.test(l)) return bad(`“${l}” is not a valid host name part.`);
  }
  const via = reduced ? ' (reduced to its host)' : '';
  if (star === 0) {
    const base = rest.join('.');
    // as the daemon's matcher (internal/netgate.Match): *.example.com covers example.com and its subdomains
    return { pattern: host, status: 'ok', note: `${host}: ${base} and every subdomain of it${via}` };
  }
  return { pattern: host, status: 'ok', note: `${host}: only this host${via}` };
}

function checkPath(raw: string): Pick<PatternLine, 'pattern' | 'status' | 'note'> {
  const bad = (note: string) => ({ pattern: '', status: 'invalid' as const, note });
  const p = raw.trim();
  if (/[\u0000-\u001f\u007f]/.test(p)) return bad('A path has no control characters.');
  if (!p.startsWith('/') && !p.startsWith('~/'))
    return bad('Start with / or ~/ : a path from the root or the home folder.');
  if (p.includes('..')) return bad('.. is not allowed.');
  if (p.endsWith('/**')) return { pattern: p, status: 'ok', note: `${p}: everything below ${p.slice(0, -3) || '/'}` };
  if (p.endsWith('/*'))
    return { pattern: p, status: 'ok', note: `${p}: what lies directly in ${p.slice(0, -2) || '/'}` };
  if (p.includes('*')) return { pattern: p, status: 'ok', note: `${p}: every path this pattern matches` };
  return { pattern: p, status: 'ok', note: `${p}: only this path` };
}

function checkMail(raw: string): Pick<PatternLine, 'pattern' | 'status' | 'note'> {
  const bad = (note: string) => ({ pattern: '', status: 'invalid' as const, note });
  const m = raw
    .trim()
    .toLowerCase()
    .replace(/^mailto:/, '');
  if (/\s/.test(m)) return bad('An address has no spaces.');
  if (m === '*') return { pattern: '*', status: 'ok', note: 'Anyone: a blank cheque if allowed.' };
  const parts = m.split('@');
  if (parts.length !== 2 || !parts[0] || !parts[1]) return bad('Write name@example.com or *@example.com.');
  if (parts[1].includes('*') || !parts[1].includes('.')) return bad('The domain after @ must be a plain domain.');
  if (parts[0] === '*') return { pattern: m, status: 'ok', note: `${m}: anyone at ${parts[1]}` };
  if (parts[0].includes('*')) return bad('A * stands for the whole name: *@example.com.');
  return { pattern: m, status: 'ok', note: `${m}: only this address` };
}

function checkGlob(raw: string): Pick<PatternLine, 'pattern' | 'status' | 'note'> {
  const p = raw.trim();
  if (/[\s\u0000-\u001f\u007f]/.test(p)) return { pattern: '', status: 'invalid', note: 'No spaces.' };
  if (p === '*') return { pattern: '*', status: 'ok', note: 'Anything: a blank cheque if allowed.' };
  return {
    pattern: p,
    status: 'ok',
    note: p.includes('*') ? `${p}: everything this pattern matches` : `${p}: only this`,
  };
}

/** What a shell would interpret, refused unquoted in an ssh command pattern (`*` and `?` are its
    wildcards): the daemon refuses the same (sshgate). */
const SHELL = /[;&|<>()$`[\]{}~#!]/;

/**
 * An ssh pattern: `<[user@]host> <command>`, the host as for the network (`*.example.com`, `:port`
 * when not 22), the command word by word, where a lone `*` is any one word and, last, any number.
 */
function checkSsh(raw: string): Pick<PatternLine, 'pattern' | 'status' | 'note'> {
  const bad = (note: string) => ({ pattern: '', status: 'invalid' as const, note });
  const p = raw.trim().replace(/ {2,}/g, ' ');
  if (/[\u0000-\u001f\u007f]/.test(p)) return bad('One line, no control characters.');
  if (p === '*')
    return { pattern: '*', status: 'ok', note: 'Every host and every command: a blank cheque if allowed.' };
  const sp = p.indexOf(' ');
  if (sp < 0) return bad(`Name the command too: “${p} *” is every command there.`);
  const where = p.slice(0, sp);
  const command = p.slice(sp + 1);
  const at = where.lastIndexOf('@');
  const user = at >= 0 ? where.slice(0, at) : '';
  const hostPort = at >= 0 ? where.slice(at + 1) : where;
  if (at >= 0 && !/^(\*|[A-Za-z0-9_.][A-Za-z0-9_.-]*)$/.test(user)) return bad(`“${user}” is not a login.`);
  const [host, port] = hostPort.split(':');
  if (port !== undefined && !/^[1-9][0-9]{0,4}$/.test(port)) return bad(`“${port}” is not a port.`);
  if (host !== '*') {
    const h = checkHost(host);
    if (h.status !== 'ok') return bad(h.note);
  } else if (port !== undefined) {
    return bad('“*” is every host on every port already.');
  }
  const unquoted = command.replace(/'[^']*'|"(\\.|[^"\\])*"|\\./g, '');
  if (/['"]/.test(unquoted)) return bad('A quote that never closes.');
  const shell = SHELL.exec(unquoted);
  if (shell) return bad(`An unquoted “${shell[0]}” would be the shell’s: quote it, or allow sh -c for pipelines.`);
  const on = `${user && user !== '*' ? user + ' at ' : ''}${host === '*' ? 'every host' : hostPort}`;
  if (command === '*') return { pattern: p, status: 'ok', note: `Every command on ${on}: a blank cheque if allowed.` };
  const words = command.split(' ');
  const rest = words.at(-1) === '*' ? ' with any arguments after it' : '';
  return { pattern: p, status: 'ok', note: `${(rest ? words.slice(0, -1) : words).join(' ')}${rest}, on ${on}` };
}

/** The target types the daemon sends (`permtree.TargetType`, target.go), each with its check. */
export type TargetTypeName = 'host' | 'path' | 'address' | 'glob' | 'ssh';

const CHECKS: Record<TargetTypeName, (raw: string) => Pick<PatternLine, 'pattern' | 'status' | 'note'>> = {
  host: checkHost,
  path: checkPath,
  address: checkMail,
  glob: checkGlob,
  ssh: checkSsh,
};

/** Check one entry for a target type (`host`, `path`, `address`, `ssh`; anything else is a glob). */
export function checkPattern(raw: string, type?: string): Pick<PatternLine, 'pattern' | 'status' | 'note'> {
  return (CHECKS[(type ?? '') as TargetTypeName] ?? checkGlob)(raw);
}

/** The lines of the sheet's text: each checked, repeated ones and ones the node has marked. */
export function parsePatterns(text: string, type: string | undefined, existing: readonly string[] = []): PatternLine[] {
  const seen = new Set<string>();
  const have = new Set(existing);
  return splitEntries(text, type).map((raw) => {
    const c = checkPattern(raw, type);
    if (c.status !== 'ok') return { raw, ...c };
    if (have.has(c.pattern)) return { raw, pattern: c.pattern, status: 'existing', note: 'Already in the list.' };
    if (seen.has(c.pattern))
      return { raw, pattern: c.pattern, status: 'duplicate', note: 'Listed twice: once is enough.' };
    seen.add(c.pattern);
    return { raw, ...c };
  });
}
