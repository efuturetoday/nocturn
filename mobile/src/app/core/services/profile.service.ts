import { Injectable, effect, inject, signal } from '@angular/core';
import { ConnectionService } from './connection.service';
import { WorkspaceService } from './workspace.service';
import type { Profile } from '../protocol/nocturn-protocol';

/**
 * ProfileService mirrors the active workspace's household profile (ADR-39): its places, language,
 * units and time zone, what it lacks, and which extension may read which field. The daemon sends the
 * whole profile after every change and every grant (`profile`), to every device, so saving is not
 * optimistic: the page shows what comes back.
 */
@Injectable({ providedIn: 'root' })
export class ProfileService {
  private readonly conn = inject(ConnectionService);
  private readonly workspaces = inject(WorkspaceService);

  private readonly _profile = signal<Profile | null>(null);
  /** The profile as the daemon last sent it; null until it has. */
  readonly profile = this._profile.asReadonly();

  constructor() {
    this.conn.onEvent((e) => {
      if (e.type === 'profile' && e.ws === this.workspaces.active()) this._profile.set(e.profile);
    });
    effect(() => {
      const ws = this.workspaces.active();
      const connected = this.conn.state() === 'connected';
      this._profile.set(null);
      if (connected && ws) this.conn.send({ cmd: 'profile.get', ws });
    });
  }

  /** Save the whole profile; what it lacks and who may read it are the daemon's and not sent back. */
  save(p: Profile): void {
    const ws = this.workspaces.active();
    if (ws) this.conn.send({ cmd: 'profile.set', ws, profile: { ...p, missing: [], access: [] } });
  }

  /** Let an extension's code read a field it declares, or stop it. */
  grant(extension: string, field: string, allow: boolean): void {
    const ws = this.workspaces.active();
    if (ws) this.conn.send({ cmd: 'profile.grant', ws, extension, field, allow });
  }
}
