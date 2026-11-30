import { Injectable, computed, effect, inject, signal } from '@angular/core';
import { ConnectionService } from './connection.service';
import { WorkspaceService } from './workspace.service';
import { isDemoUrl } from '../demo/is-demo';
import type { SecretSource, SourceProvider } from '../protocol/nocturn-protocol';

/** What the owner fills in to add a source of a provider. The credentials are handed over once. */
export interface SecretSourceForm {
  /** The provider (`SourceProvider.type`). */
  type: string;
  /** The source's name in the workspace: new, or with `replace` the one whose settings and
      credentials are replaced. */
  name: string;
  replace?: boolean;
  /** The provider's settings form, filled in; an empty value is left out. */
  settings: Record<string, string>;
  /** How often it is synced, as Go writes a duration ("5m"); absent is five minutes. */
  sync?: string;
  /** The provider's credentials form, every field. */
  credentials: Record<string, string>;
}

/** What an edit changes: an absent field, and a setting not named, stays as it is. No credential is
    in it. */
export interface SecretSourceEdit {
  newName?: string;
  /** The settings changed; "" clears one. */
  settings?: Record<string, string>;
  sync?: string;
}

/** Where the last add (or edit) stands: nothing asked, on its way, taken by the daemon, or refused (why). */
export type AddState =
  { kind: 'idle' } | { kind: 'sending'; name: string } | { kind: 'added' } | { kind: 'refused'; why: string };

/**
 * SecretSourceService mirrors the password stores the ACTIVE workspace reads its secrets from
 * (ADR-28), each a source under the name the owner gave it, each item a node of the permission tree;
 * and the kinds of store there are (`providers`: each with its settings and credentials as forms, which
 * the pages draw; the app names no provider itself).
 *
 * Adding one hands the daemon the credentials its provider declares (a Vaultwarden's API key, email and
 * master password). They leave this service in the one command that carries them and are kept nowhere
 * here: not in a signal, not in a log. The daemon refuses an add over a connection that is not private
 * (no TLS, not this machine, not the home network), and its list says beforehand whether this
 * connection is (`private`), so the page can say why before anything is typed. In demo mode nothing
 * is sent at all.
 *
 * Removing and syncing are not optimistic: the daemon sends every device that may manage the list
 * once they are done. A refusal (`error` "secretsource.<action>: …") is kept in `error`.
 */
@Injectable({ providedIn: 'root' })
export class SecretSourceService {
  private readonly conn = inject(ConnectionService);
  private readonly workspaces = inject(WorkspaceService);

  private readonly _providers = signal<SourceProvider[]>([]);
  /** The kinds of store a source can be, in the order the daemon offers them. */
  readonly providers = this._providers.asReadonly();

  private readonly _sources = signal<SecretSource[]>([]);
  /** The configured sources, in the order they were added. */
  readonly sources = this._sources.asReadonly();

  private readonly _loaded = signal(false);
  /** True once the daemon has answered for the active workspace. */
  readonly loaded = this._loaded.asReadonly();

  private readonly _private = signal(false);
  /** This connection may carry credentials: TLS, or the machine nocturn runs on. */
  readonly private = this._private.asReadonly();

  private readonly _error = signal<string | null>(null);
  /** The daemon's refusal of the last remove or sync, in its words. */
  readonly error = this._error.asReadonly();

  private readonly _add = signal<AddState>({ kind: 'idle' });
  /** Where the last add stands. */
  readonly add = this._add.asReadonly();

  private readonly _update = signal<AddState>({ kind: 'idle' });
  /** Where the last edit stands; `sending` names the source as it will be called. */
  readonly update = this._update.asReadonly();

  private readonly _busy = signal<ReadonlySet<string>>(new Set());
  /** Sources a sync or a removal was asked for and not answered yet. */
  readonly busy = this._busy.asReadonly();

  /** Sample data: a source to look at, and nothing ever sent. */
  readonly demo = computed(() => isDemoUrl(this.conn.currentUrl()));

  constructor() {
    this.conn.onEvent((e) => {
      if (e.type === 'error' && e.text.startsWith('secretsource.')) {
        const why = e.text.replace(/^secretsource\.[a-z]+: /, '');
        if (e.text.startsWith('secretsource.add:')) this._add.set({ kind: 'refused', why });
        else if (e.text.startsWith('secretsource.update:')) this._update.set({ kind: 'refused', why });
        else this._error.set(why);
        this._busy.set(new Set());
        return;
      }
      if (e.type === 'secretsource.providers') {
        this._providers.set(e.items);
        return;
      }
      if (e.type !== 'secretsource.list' || e.ws !== this.workspaces.active()) return;
      this._sources.set(e.items);
      this._private.set(e.private);
      this._loaded.set(true);
      this._error.set(null);
      const add = this._add();
      if (add.kind === 'sending' && e.items.some((s) => s.name === add.name)) this._add.set({ kind: 'added' });
      const update = this._update();
      if (update.kind === 'sending' && e.items.some((s) => s.name === update.name)) this._update.set({ kind: 'added' });
      // A source no longer syncing, or gone, is answered.
      const busy = [...this._busy()].filter((n) => e.items.some((s) => s.name === n && s.syncing));
      this._busy.set(new Set(busy));
    });

    effect(() => {
      const ws = this.workspaces.active();
      const connected = this.conn.state() === 'connected';
      this._sources.set([]);
      this._loaded.set(false);
      this._private.set(false);
      if (connected && ws) this.list(ws);
    });
    // The providers are the daemon's, not a workspace's: asked once per connection.
    effect(() => {
      if (this.conn.state() === 'connected') this.conn.send({ cmd: 'secretsource.providers' });
    });
  }

  /** The provider of a type, once the daemon has named them. */
  provider(type: string): SourceProvider | undefined {
    return this._providers().find((p) => p.type === type);
  }

  /** Request the sources of ws (default: the active workspace). */
  list(ws?: string): void {
    const target = ws ?? this.workspaces.active();
    if (!target) return;
    this.conn.send({ cmd: 'secretsource.list', ws: target });
  }

  /**
   * Add a source of a provider under a new name, or with `replace` give the source of that name new
   * settings and credentials. Refused here, without sending anything, in demo mode and on a connection
   * the daemon said is not private.
   */
  addSource(form: SecretSourceForm): void {
    const ws = this.workspaces.active();
    if (!ws) return;
    if (this.demo()) {
      this._add.set({ kind: 'refused', why: 'Adding a source is unavailable in demo mode; nothing was sent.' });
      return;
    }
    if (!this._private()) {
      this._add.set({ kind: 'refused', why: notPrivate(form.type) });
      return;
    }
    this._add.set({ kind: 'sending', name: form.name });
    this.conn.send({
      cmd: 'secretsource.add',
      ws,
      sourceType: form.type,
      name: form.name,
      replace: form.replace || undefined,
      settings: form.settings,
      sync: form.sync || undefined,
      credentials: form.credentials,
    });
  }

  /**
   * Edit a source without its credentials: a new name (its aliases and the rules on its items follow
   * it), its settings or its sync. Sent over any connection, as it carries no credential; a setting
   * the provider pins to the credentials (a Vaultwarden's server) is a replace, with them. In demo
   * mode the sample source changes.
   */
  updateSource(name: string, edit: SecretSourceEdit): void {
    const ws = this.workspaces.active();
    if (!ws) return;
    this._update.set({ kind: 'sending', name: edit.newName ?? name });
    this.conn.send({ cmd: 'secretsource.update', ws, name, ...edit });
  }

  /** Forget the last edit's outcome. */
  resetUpdate(): void {
    this._update.set({ kind: 'idle' });
  }

  /** Forget the last add's outcome, as a form that opens again starts afresh. */
  resetAdd(): void {
    this._add.set({ kind: 'idle' });
  }

  /** Forget a source, its credentials and every rule on its items. */
  remove(name: string): void {
    const ws = this.workspaces.active();
    if (!ws) return;
    this._error.set(null);
    this._busy.set(new Set([...this._busy(), name]));
    this.conn.send({ cmd: 'secretsource.remove', ws, name });
  }

  /** Unlock a source if it is locked and sync it now. */
  sync(name: string): void {
    const ws = this.workspaces.active();
    if (!ws) return;
    this._error.set(null);
    this._busy.set(new Set([...this._busy(), name]));
    this.conn.send({ cmd: 'secretsource.sync', ws, name });
  }
}

/** Why an add is not sent from here: the same reason the daemon gives. */
export function notPrivate(type: string): string {
  return (
    'This connection is neither encrypted nor from the home network, so the credentials would cross the ' +
    'internet in clear. Add the source from the home network, on the machine nocturn runs on ' +
    `(nocturn secret source add ${type} --name …), or reach nocturn over TLS.`
  );
}
