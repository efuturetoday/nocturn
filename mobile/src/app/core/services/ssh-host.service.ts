import { Injectable, effect, inject, signal } from '@angular/core';
import { ConnectionService } from './connection.service';
import { WorkspaceService } from './workspace.service';
import type { SSHHost, SSHKey } from '../protocol/nocturn-protocol';

/**
 * SshHostService mirrors the SSH hosts of the ACTIVE workspace, the connections of the built-in SSH
 * extension: the SSH keys the assistant may log in with and where (`keys`), and the host keys it
 * trusts, each one a person approved the first time a command went to its host. `ssh_exec` runs there only while the host presents
 * exactly that key, and refuses a changed one; removing a key is how a new one gets approved, since
 * the next command asks about it.
 *
 * Removing is not optimistic: the daemon broadcasts the list that is left to every device. A refusal
 * (`error` "sshhost.forget: …") is kept in `error` for the page to say and to let go of the key.
 * Trusting a key is an approval of kind `ssh.hostkey`, and the daemon sends no list after it: once
 * such a question is answered, the list is asked for again, as it is after a new SSH key is made
 * (SecretService.createSshKey).
 */
@Injectable({ providedIn: 'root' })
export class SshHostService {
  private readonly conn = inject(ConnectionService);
  private readonly workspaces = inject(WorkspaceService);

  private readonly _hosts = signal<SSHHost[]>([]);
  /** The trusted keys, by host (the daemon's order). */
  readonly hosts = this._hosts.asReadonly();

  private readonly _keys = signal<SSHKey[]>([]);
  /** The SSH keys the assistant may log in with, by alias, each with where it logs in. */
  readonly keys = this._keys.asReadonly();

  private readonly _loaded = signal(false);
  /** True once the daemon has answered for the active workspace: an empty list is then really empty. */
  readonly loaded = this._loaded.asReadonly();

  private readonly _error = signal<string | null>(null);
  /** The daemon's refusal of the last command here, in its words; null after a list or a new try. */
  readonly error = this._error.asReadonly();

  /** Open host-key questions, by approval id, with the workspace each would trust its key in. */
  private readonly hostKeyAsks = new Map<string, string>();

  constructor() {
    this.conn.onEvent((e) => {
      if (e.type === 'error' && e.text.startsWith('sshhost.')) {
        this._error.set(e.text.replace(/^sshhost\.[a-zA-Z]+: /, ''));
        return;
      }
      if (e.type === 'approval.request' && e.kind === 'ssh.hostkey') {
        this.hostKeyAsks.set(e.id, e.ws ?? this.workspaces.active() ?? '');
        return;
      }
      if (e.type === 'secret.created' && e.ws === this.workspaces.active()) {
        this.list(e.ws);
        return;
      }
      if (e.type === 'approval.resolved') {
        const ws = this.hostKeyAsks.get(e.id);
        if (ws === undefined) return;
        this.hostKeyAsks.delete(e.id);
        if (ws === this.workspaces.active()) this.list(ws);
        return;
      }
      if (e.type !== 'sshhost.list' || e.ws !== this.workspaces.active()) return;
      this._hosts.set(e.items);
      this._keys.set(e.keys ?? []);
      this._loaded.set(true);
      this._error.set(null);
    });

    // Clear first: a key of the previous workspace shown against this one would be a wrong answer.
    effect(() => {
      const ws = this.workspaces.active();
      const connected = this.conn.state() === 'connected';
      this._hosts.set([]);
      this._keys.set([]);
      this._loaded.set(false);
      if (connected && ws) this.list(ws);
    });
  }

  /** Request the trusted keys of ws (default: the active workspace). */
  list(ws?: string): void {
    const target = ws ?? this.workspaces.active();
    if (!target) return;
    this.conn.send({ cmd: 'sshhost.list', ws: target });
  }

  /** Stop trusting a host's key. The next command to the host asks about its key again. */
  forget(host: string): void {
    const ws = this.workspaces.active();
    if (!ws) return;
    this._error.set(null);
    this.conn.send({ cmd: 'sshhost.forget', ws, host });
  }
}
