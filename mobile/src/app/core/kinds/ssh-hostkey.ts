import type { KindWords } from './kind';

/** A host key's target read back: `fw.home.example ssh-ed25519 SHA256:…`. */
export interface HostKeyTarget {
  host: string;
  type: string;
  fingerprint: string;
}

export function hostKeyTarget(target: string | undefined): HostKeyTarget | undefined {
  const parts = target?.split(' ') ?? [];
  if (parts.length !== 3 || parts.some((p) => !p)) return undefined;
  return { host: parts[0], type: parts[1], fingerprint: parts[2] };
}

export const SSH_HOSTKEY: KindWords = {
  kind: 'ssh.hostkey',
  label: 'Trusting an SSH host key',
  ask: (t) => {
    const k = hostKeyTarget(t);
    return k ? `Trust the SSH host key of ${k.host}?` : 'Trust an SSH host key?';
  },
  asksFirst: true,
};
