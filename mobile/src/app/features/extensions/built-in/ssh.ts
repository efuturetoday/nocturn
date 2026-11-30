import type { SSHHost, SSHKey } from '../../../core/protocol/nocturn-protocol';

/**
 * The SSH extension's connections are hosts: a place the assistant logs in to with one of the SSH
 * keys, whose host key a person trusted (or will be asked about at the first command). A host is
 * known from either side, so the rows are the union of the keys' logins and the trusted host keys.
 */
export interface SshHostRow {
  /** host, or host:port when not 22. */
  host: string;
  /** Who logs in there with which key: `admin · vault/nas-admin`. */
  logins: { user: string; key: SSHKey }[];
  /** The host key trusted for it, when one is. */
  trusted?: SSHHost;
}

/** An address as a row names it: without the login and without the default port. */
export function hostOf(address: string): string {
  const at = address.lastIndexOf('@');
  const host = at >= 0 ? address.slice(at + 1) : address;
  return host.endsWith(':22') ? host.slice(0, -3) : host;
}

/** The user of a login, "" when it names none. */
function userOf(address: string): string {
  const at = address.lastIndexOf('@');
  return at >= 0 ? address.slice(0, at) : '';
}

/** Every host the keys log in to or a host key is trusted for, by name. */
export function sshHostRows(keys: readonly SSHKey[], trusted: readonly SSHHost[]): SshHostRow[] {
  const rows = new Map<string, SshHostRow>();
  const row = (host: string) => {
    let r = rows.get(host);
    if (!r) rows.set(host, (r = { host, logins: [] }));
    return r;
  };
  for (const k of keys) for (const l of k.logins) row(hostOf(l)).logins.push({ user: userOf(l), key: k });
  for (const t of trusted) row(hostOf(t.host)).trusted = t;
  return [...rows.values()].sort((a, b) => a.host.localeCompare(b.host));
}

/** A key's name as a person reads it: a source item's own name, else its alias. */
export function keyName(k: SSHKey): string {
  return k.label || k.alias;
}

/** Where a key is kept, in words. */
export function keptIn(k: SSHKey): string {
  return k.source === 'vault' ? 'nocturn’s vault' : k.source;
}

/** A host row's sub-line: who logs in with which key, then how its host key stands. */
export function hostSub(r: SshHostRow, age: (iso: string) => string): string {
  const logins = r.logins.map((l) => [l.user, keyName(l.key)].filter(Boolean).join(' · ')).join(', ');
  const key = r.trusted
    ? `${r.trusted.type} ${r.trusted.fingerprint} · trusted ${age(r.trusted.added)}`
    : 'host key asked at the first command';
  return [logins || 'no key logs in here', key].join(' · ');
}

/** The hosts an SSH key is offered for, typed one per comma or space: `nas.home.example, fw:2222`. */
export function parseHosts(text: string): string[] {
  return text
    .split(/[\s,]+/)
    .map((h) => h.trim())
    .filter(Boolean);
}

/** Whether a host as the daemon takes it for an SSH key: a name or an address, an optional port. */
export function validHost(h: string): boolean {
  return /^(\[[0-9a-f:]+\]|[a-z0-9]([a-z0-9.-]*[a-z0-9])?)(:\d{1,5})?$/i.test(h);
}

/** Whether a pasted private key looks like one: a PEM block of a private key. */
export function looksLikeKey(text: string): boolean {
  return /-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]+-----END [A-Z ]*PRIVATE KEY-----/.test(text.trim());
}
