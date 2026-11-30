import { Injectable, computed, effect, inject, signal } from '@angular/core';
import { ConnectionService } from './connection.service';
import { WorkspaceService } from './workspace.service';
import type { AgentRequest, Cell, PermissionTree, ServerEvent } from '../protocol/nocturn-protocol';

/** One edit in flight: the cell the owner chose at a place, shown until the tree says what it is. */
export interface PendingCell {
  holder: string;
  node: string;
  target: string;
  cell: Cell;
}

const key = (holder: string, node: string, target = ''): string => `${holder}|${node}|${target}`;

/**
 * PermissionTreeService mirrors the ACTIVE workspace's permission tree (ADR-29): every holder's
 * column over every tool, target pattern and secret, with where each cell comes from
 * (`permission.tree`), and the agents' requests beside what they hold (`agent.request`).
 *
 * Edits are not optimistic in the store: `permission.set`, `permission.clear`, `permission.end` and
 * `agent.accept` change the daemon's tree, the daemon broadcasts `permission.changed`, and every
 * device asks for the tree again, so they converge on the daemon's and never on a guess. What the
 * owner just chose is kept as a pending cell until the tree arrives, so a switch does not jump back
 * in between; a refusal (an `error` naming the command) drops it and is kept as `refusal` for the
 * page to say, and a stored rule that does not mean what it seems to is kept as `warning`.
 */
@Injectable({ providedIn: 'root' })
export class PermissionTreeService {
  private readonly conn = inject(ConnectionService);
  private readonly workspaces = inject(WorkspaceService);

  private readonly _tree = signal<PermissionTree | null>(null);
  /** The active workspace's tree; null until it arrives. */
  readonly tree = this._tree.asReadonly();

  private readonly _loading = signal(false);
  /** A tree was asked for and has not arrived. */
  readonly loading = this._loading.asReadonly();

  private readonly _error = signal<string | null>(null);
  /** Why the tree could not be read. */
  readonly error = this._error.asReadonly();

  private readonly _refusal = signal<string | null>(null);
  /** Why the last edit was refused, in the daemon's words. */
  readonly refusal = this._refusal.asReadonly();

  private readonly _warning = signal<string | null>(null);
  /** What the daemon said about the last rule it stored ("covers no target"). */
  readonly warning = this._warning.asReadonly();

  private readonly _pending = signal<ReadonlyMap<string, PendingCell>>(new Map());

  private readonly _requests = signal<ReadonlyMap<string, AgentRequest>>(new Map());
  /** The agents' requests by agent name. */
  readonly requests = this._requests.asReadonly();

  private readonly _requestError = signal<string | null>(null);
  /** Why a request could not be read or accepted. */
  readonly requestError = this._requestError.asReadonly();

  /** The agents with tools they asked for and do not have, by name. */
  readonly pendingByAgent = computed(() => {
    const out = new Map<string, string[]>();
    for (const [name, r] of this._requests()) {
      const tools = r.tools.filter((t) => t.pending).map((t) => t.tool);
      if (tools.length) out.set(name, tools);
    }
    return out;
  });

  constructor() {
    this.conn.onEvent((e) => this.reduce(e));

    // Another workspace is another tree: drop the old one at once, then ask on (re)connect.
    effect(() => {
      const ws = this.workspaces.active();
      const connected = this.conn.state() === 'connected';
      this._tree.set(null);
      this._requests.set(new Map());
      this._error.set(null);
      this._pending.set(new Map());
      if (connected && ws) this.refresh();
    });
  }

  /** Ask for the tree again. */
  refresh(): void {
    const ws = this.workspaces.active();
    if (!ws || !this.conn.connected()) return;
    this._loading.set(true);
    this._error.set(null);
    this.conn.send({ cmd: 'permission.tree', ws });
  }

  /** The cell the owner chose at a place and the tree does not show yet. */
  pending(holder: string, node: string, target = ''): Cell | null {
    return this._pending().get(key(holder, node, target))?.cell ?? null;
  }

  /** Set the owner's rule for holder at node (and a target pattern under it). */
  set(holder: string, node: string, target: string, cell: Cell, lock = false): void {
    const ws = this.workspaces.active();
    if (!ws) return;
    this._refusal.set(null);
    this._warning.set(null);
    this._pending.update((m) => new Map(m).set(key(holder, node, target), { holder, node, target, cell }));
    this.conn.send({ cmd: 'permission.set', ws, holder, node, ...(target ? { target } : {}), cell, lock });
  }

  /** Drop the owner's rule for holder at a place: what lies above decides again. */
  clear(holder: string, node: string, target = ''): void {
    const ws = this.workspaces.active();
    if (!ws) return;
    this._refusal.set(null);
    this.conn.send({ cmd: 'permission.clear', ws, holder, node, ...(target ? { target } : {}) });
  }

  /** End one chat's timed grant at a place: the next call there asks again. */
  end(chat: string, node: string, target = ''): void {
    const ws = this.workspaces.active();
    if (!ws) return;
    this._refusal.set(null);
    this.conn.send({ cmd: 'permission.end', ws, chat, node, ...(target ? { target } : {}) });
  }

  /** Ask what an agent requests beside what it holds. */
  request(name: string): void {
    const ws = this.workspaces.active();
    if (!ws || !this.conn.connected()) return;
    this._requestError.set(null);
    this.conn.send({ cmd: 'agent.request', ws, name });
  }

  /** Accept an agent's request, with the owner's own cell where it differs from the proposal. */
  accept(name: string, cells: Record<string, Cell>): void {
    const ws = this.workspaces.active();
    if (!ws) return;
    this._requestError.set(null);
    this.conn.send({ cmd: 'agent.accept', ws, name, ...(Object.keys(cells).length ? { cells } : {}) });
  }

  /** Forget the last refusal and warning once the page has said them. */
  dismissNotes(): void {
    this._refusal.set(null);
    this._warning.set(null);
  }

  private reduce(e: ServerEvent): void {
    const ws = this.workspaces.active();
    switch (e.type) {
      case 'permission.tree':
        if (e.ws !== ws) return;
        this._tree.set(e.tree);
        this._loading.set(false);
        this._pending.set(new Map());
        // What an agent holds is part of the tree: its request is read again with it.
        for (const h of e.tree.holders) if (h.kind === 'agent') this.request(h.id.slice('agent:'.length));
        return;
      case 'permission.changed':
        if (e.ws === ws) this.refresh();
        return;
      case 'permission.saved':
        if (e.ws === ws && e.warn) this._warning.set(e.warn);
        return;
      case 'agent.request':
        if (e.ws !== ws) return;
        this._requests.update((m) => new Map(m).set(e.request.agent, e.request));
        return;
      case 'error':
        this.failed(e.text);
        return;
    }
  }

  /** An error names the command it answers; only this service's commands are its business. */
  private failed(text: string): void {
    if (text.startsWith('permission.tree')) {
      this._loading.set(false);
      this._error.set(text);
    } else if (/^(bad )?permission\.(set|clear|end)/.test(text)) {
      this._pending.set(new Map());
      this._refusal.set(text);
    } else if (/^(bad )?agent\.(request|accept)/.test(text)) {
      this._requestError.set(text);
    }
  }
}
