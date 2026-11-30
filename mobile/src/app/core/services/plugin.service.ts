import { Injectable, inject, signal, effect } from '@angular/core';
import { ConnectionService } from './connection.service';
import { WorkspaceService } from './workspace.service';
import type { Plugin, PluginSettings } from '../protocol/nocturn-protocol';

/**
 * PluginService mirrors the ACTIVE workspace's installed plugins — the same state sync the rest of
 * the control plane uses: send `plugin.list`, replace the state from the pushed one, re-list on
 * (re)connect and on a workspace switch.
 *
 * It exists for one screen and one question: the library has to know whether an entry is already
 * installed, and for a plugin nothing else on the client could answer that. Skills are matched by
 * their frontmatter name and MCP servers by their folder; a plugin's identity is its folder too, and
 * only the daemon knows what is in it.
 *
 * Installing is not here: that is `library.install`, which carries an id and never code. Removing is,
 * and it takes the plugin's standing permissions with it — see the daemon's removePlugin.
 */
@Injectable({ providedIn: 'root' })
export class PluginService {
  private readonly conn = inject(ConnectionService);
  private readonly workspaces = inject(WorkspaceService);

  private readonly _plugins = signal<Plugin[]>([]);
  /** The active workspace's installed plugins, in the daemon's order. */
  readonly plugins = this._plugins.asReadonly();

  private readonly _settings = signal<Record<string, PluginSettings>>({});
  /** Each plugin's settings form, its stored values and which credential holds a value, as the
      daemon last sent them (`plugin.settings`). A credential's value never comes back. */
  readonly settings = this._settings.asReadonly();

  constructor() {
    this.conn.onEvent((e) => {
      if (e.type === 'plugin.settings' && e.ws === this.workspaces.active()) {
        this._settings.update((all) => ({ ...all, [e.settings.plugin]: e.settings }));
        return;
      }
      if (e.type !== 'plugin.list') return;
      if (e.ws !== this.workspaces.active()) return;
      this._plugins.set(e.items);
    });

    // Clear first, so a switch never shows the previous workspace's plugins while the new list is
    // in flight — an "installed" marker from another workspace is a wrong answer, not a stale one.
    effect(() => {
      const ws = this.workspaces.active();
      const connected = this.conn.state() === 'connected';
      this._plugins.set([]);
      this._settings.set({});
      if (connected && ws) this.list(ws);
    });
  }

  /**
   * Delete a plugin: its folder, the token in it, and the remembered permission for the hosts its
   * credential rode to. Not optimistic — the daemon broadcasts to every device, and a local edit
   * would race that broadcast.
   */
  remove(name: string): void {
    const ws = this.workspaces.active();
    if (!ws) return;
    this.conn.send({ cmd: 'plugin.remove', ws, name });
  }

  /** Ask for one plugin's settings: its form, what is stored, which credential holds a value. */
  readSettings(name: string): void {
    const ws = this.workspaces.active();
    if (ws) this.conn.send({ cmd: 'plugin.settings', ws, plugin: name });
  }

  /**
   * Save a plugin's settings (replacing the stored set), write the secrets typed in (each once, never
   * read back) and forget the ones named. The daemon checks them all and answers with the settings
   * as they then stand.
   */
  configure(
    name: string,
    values: Record<string, string>,
    secrets: Record<string, string>,
    forget: string[] = [],
  ): void {
    const ws = this.workspaces.active();
    if (!ws) return;
    this.conn.send({
      cmd: 'plugin.configure',
      ws,
      plugin: name,
      values,
      ...(Object.keys(secrets).length ? { secrets } : {}),
      ...(forget.length ? { forget } : {}),
    });
  }

  /** Request the plugins for ws (default: the active workspace). */
  list(ws?: string): void {
    const target = ws ?? this.workspaces.active();
    if (!target) return;
    this.conn.send({ cmd: 'plugin.list', ws: target });
  }
}
