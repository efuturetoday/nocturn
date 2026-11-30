import { Injectable, computed, effect, inject, signal } from '@angular/core';
import { ConnectionService } from './connection.service';
import { WorkspaceService } from './workspace.service';
import { isDemoUrl } from '../demo/is-demo';
import type { SecretChoice } from '../protocol/nocturn-protocol';

/** Where the last bind or create stands: nothing asked, on its way, taken by the daemon, or refused (why). */
export type SecretAction =
  | { kind: 'idle' }
  | { kind: 'sending'; consumer?: string; alias?: string }
  | { kind: 'done'; consumer?: string; alias: string }
  | { kind: 'refused'; why: string };

/**
 * SecretService is the one way a consumer gets its credential from this app (ADR-28): the secrets the
 * ACTIVE workspace can give (`secret.list`: vault entries and source items by alias, type and the hosts
 * each may go to, never a value), giving one to a consumer (`secret.bind`), and making a new entry of
 * nocturn's vault for a consumer's host (`secret.create`). A consumer is `<extension>[/<credential>]`:
 * an MCP server by its name, a plugin's credential by plugin and credential.
 *
 * A create carries the value, once. It leaves this service in that command and is kept nowhere here.
 * The daemon refuses it over a connection that is not private (no TLS, not this machine), and its list
 * says beforehand whether this connection is (`private`), so a picker can say why before anything is
 * typed. In demo mode nothing is sent at all.
 */
@Injectable({ providedIn: 'root' })
export class SecretService {
  private readonly conn = inject(ConnectionService);
  private readonly workspaces = inject(WorkspaceService);

  private readonly _choices = signal<SecretChoice[]>([]);
  /** The secrets a consumer can be given, by alias. */
  readonly choices = this._choices.asReadonly();

  private readonly _loaded = signal(false);
  /** True once the daemon has answered for the active workspace. */
  readonly loaded = this._loaded.asReadonly();

  private readonly _private = signal(false);
  /** This connection may carry a secret's value: TLS, or the machine nocturn runs on. */
  readonly private = this._private.asReadonly();

  private readonly _action = signal<SecretAction>({ kind: 'idle' });
  /** Where the last bind or create stands. */
  readonly action = this._action.asReadonly();

  /** Sample data: secrets to choose from, and no value ever sent. */
  readonly demo = computed(() => isDemoUrl(this.conn.currentUrl()));

  constructor() {
    this.conn.onEvent((e) => {
      if (e.type === 'error' && e.text.startsWith('secret.')) {
        this._action.set({ kind: 'refused', why: e.text.replace(/^secret\.[a-z]+: (refused: )?/, '') });
        return;
      }
      if (e.type === 'secret.bound' && e.ws === this.workspaces.active()) {
        this._action.set({ kind: 'done', consumer: e.consumer, alias: e.alias });
        return;
      }
      if (e.type === 'secret.created' && e.ws === this.workspaces.active()) {
        const a = this._action();
        // A create that also binds is done once the bind is; one that only makes is done now.
        if (a.kind === 'sending' && !a.consumer) this._action.set({ kind: 'done', alias: e.alias });
        return;
      }
      if (e.type !== 'secret.list' || e.ws !== this.workspaces.active()) return;
      this._choices.set(e.items);
      this._private.set(e.private);
      this._loaded.set(true);
    });

    effect(() => {
      const ws = this.workspaces.active();
      const connected = this.conn.state() === 'connected';
      this._choices.set([]);
      this._loaded.set(false);
      this._private.set(false);
      if (connected && ws) this.list(ws);
    });
  }

  /** Request the secrets of ws (default: the active workspace). */
  list(ws?: string): void {
    const target = ws ?? this.workspaces.active();
    if (!target) return;
    this.conn.send({ cmd: 'secret.list', ws: target });
  }

  /** Give a consumer the secret of alias. */
  bind(consumer: string, alias: string): void {
    const ws = this.workspaces.active();
    if (!ws) return;
    this._action.set({ kind: 'sending', consumer, alias });
    this.conn.send({ cmd: 'secret.bind', ws, consumer, alias });
  }

  /**
   * Make the secret vault/<name> for hosts and, with bind, give it to that consumer. Refused here,
   * without sending anything, in demo mode and on a connection the daemon said is not private.
   * Returns whether it was sent.
   */
  create(name: string, value: string, hosts: string[], bind?: string): boolean {
    return this.make({ name, value, hosts, bind });
  }

  /**
   * Make the SSH key vault/<name>: its private key, logging in as user at each of hosts. Refused here
   * as a create is. Returns whether it was sent.
   */
  createSshKey(name: string, key: string, user: string, hosts: string[]): boolean {
    return this.make({ name, value: key, hosts, sshUser: user });
  }

  private make(m: { name: string; value: string; hosts: string[]; bind?: string; sshUser?: string }): boolean {
    const { name, value, hosts, bind, sshUser } = m;
    const ws = this.workspaces.active();
    if (!ws) return false;
    if (this.demo()) {
      this._action.set({
        kind: 'refused',
        why: 'Sample data keeps no values, so nothing was sent. Use one you keep instead.',
      });
      return false;
    }
    if (!this._private()) {
      this._action.set({ kind: 'refused', why: NOT_PRIVATE_VALUE });
      return false;
    }
    this._action.set({ kind: 'sending', consumer: bind, alias: `vault/${name}` });
    this.conn.send({ cmd: 'secret.create', ws, name, value, hosts, bind, sshUser });
    return true;
  }

  /** Forget the last action's outcome, as a picker that opens again starts afresh. */
  reset(): void {
    this._action.set({ kind: 'idle' });
  }
}

/** Why a value is not typed here: the same reason the daemon gives, said calmly. */
export const NOT_PRIVATE_VALUE =
  'This connection is neither encrypted nor on your home network, so a value typed here would cross the internet in clear.';

/** The terminal's way to make the same secret, for a picker that cannot take its value. */
export function cliCommand(name: string, hosts: readonly string[]): string {
  return `nocturn secret set vault/${name || '<name>'} ${hosts.map((h) => `--host ${h}`).join(' ')}`.trim();
}

/** A vault entry's name the daemon accepts (`secret/vault/<name>`). */
export const VAULT_NAME = /^[a-z0-9][a-z0-9._-]{0,63}$/;

/** A name for a consumer's new secret: its words, lower-cased, as the vault takes them. */
export function suggestName(consumer: string): string {
  const s = consumer
    .toLowerCase()
    .replace(/[^a-z0-9._-]+/g, '-')
    .replace(/^[^a-z0-9]+|-+$/g, '')
    .slice(0, 64);
  return s || 'secret';
}

/** The name a consumer's new vault entry gets, never asked: `suggestName`'s, with `-2`, `-3` … after
    it while the vault holds that name already. */
export function freeName(consumer: string, choices: readonly SecretChoice[]): string {
  const base = suggestName(consumer);
  const taken = new Set(choices.map((c) => c.alias));
  if (!taken.has(`vault/${base}`)) return base;
  for (let n = 2; ; n++) {
    const tail = `-${n}`;
    const name = base.slice(0, 64 - tail.length) + tail;
    if (!taken.has(`vault/${name}`)) return name;
  }
}

/** Whether a secret may go to every one of hosts. */
export function fits(choice: SecretChoice, hosts: readonly string[]): boolean {
  return hosts.length > 0 && hosts.every((h) => choice.destinations.includes(h.toLowerCase()));
}
