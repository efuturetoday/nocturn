import type { KindWords, Phrase } from './kind';

/** An ssh command's target read back: the login, the host (with `:port` when not 22) and the command
    line, as `ssh_exec` checks it (`admin@fw.home.example systemctl status nginx`). */
export interface SshTarget {
  user: string;
  host: string;
  command: string;
}

export function sshTarget(target: string | undefined): SshTarget | undefined {
  if (!target) return undefined;
  const sp = target.indexOf(' ');
  const at = sp > 0 ? target.lastIndexOf('@', sp) : -1;
  if (at <= 0 || sp === target.length - 1) return undefined;
  return { user: target.slice(0, at), host: target.slice(at + 1, sp), command: target.slice(sp + 1) };
}

/** The question of an ssh command, which `ssh_exec` asks too. */
export const sshPhrase: Phrase = (t) => {
  const s = sshTarget(t);
  return s ? `Run a command on ${s.host} as ${s.user}?` : 'Run a command on a server?';
};

export const SSH: KindWords = {
  kind: 'ssh',
  label: 'Running a command over SSH',
  ask: sshPhrase,
  destination: (t) => sshTarget(t)?.host,
};
