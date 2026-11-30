import { Injectable, computed, effect, inject, signal } from '@angular/core';
import { ConnectionService } from './connection.service';
import { WorkspaceService } from './workspace.service';
import { isDemoUrl } from '../demo/is-demo';
import type { Mailbox } from '../protocol/nocturn-protocol';

/** What the owner fills in to set the mailbox up or edit it. */
export interface MailForm {
  user: string;
  from?: string;
  /** host:port; on a first setup an empty one is found from the address. */
  imap?: string;
  smtp?: string;
  /** The mailbox's password, for both servers; empty keeps the stored ones (an edit). */
  password?: string;
}

/** Where the last setup stands: nothing asked, on its way, taken by the daemon, or refused (why). */
export type MailSetupState =
  { kind: 'idle' } | { kind: 'sending' } | { kind: 'done' } | { kind: 'refused'; why: string };

/** How the last check went: not asked, on its way, or its answer. */
export type MailCheckState = { kind: 'idle' } | { kind: 'checking' } | { kind: 'done'; ok: boolean; text: string };

/**
 * MailService mirrors the ACTIVE workspace's mailbox (ADR-17), the one connection of the built-in Mail
 * extension: its account and which passwords are stored (`mail.show`), setting it up or editing it
 * (`mail.setup`: the daemon logs in to both servers before it writes anything), checking it and
 * removing it.
 *
 * A setup with a password carries it once, in that command, and keeps it nowhere here. The daemon
 * refuses it over a connection that is not private, and its answer says beforehand whether this one is
 * (`private`). An edit without a password logs in with the stored ones and goes anywhere. In demo mode
 * no password is sent.
 */
@Injectable({ providedIn: 'root' })
export class MailService {
  private readonly conn = inject(ConnectionService);
  private readonly workspaces = inject(WorkspaceService);

  private readonly _mailbox = signal<Mailbox | null>(null);
  /** The mailbox; null when the workspace has none (or before the answer, see `loaded`). */
  readonly mailbox = this._mailbox.asReadonly();

  private readonly _loaded = signal(false);
  /** True once the daemon has answered for the active workspace. */
  readonly loaded = this._loaded.asReadonly();

  private readonly _private = signal(false);
  /** This connection may carry the password. */
  readonly private = this._private.asReadonly();

  private readonly _setup = signal<MailSetupState>({ kind: 'idle' });
  /** Where the last setup or edit stands. */
  readonly setupState = this._setup.asReadonly();

  private readonly _check = signal<MailCheckState>({ kind: 'idle' });
  /** How the last check went. */
  readonly checkState = this._check.asReadonly();

  private readonly _error = signal<string | null>(null);
  /** The daemon's refusal of the last check or removal, in its words. */
  readonly error = this._error.asReadonly();

  /** Sample data: a mailbox to look at, and no password ever sent. */
  readonly demo = computed(() => isDemoUrl(this.conn.currentUrl()));

  constructor() {
    this.conn.onEvent((e) => {
      if (e.type === 'error' && e.text.startsWith('mail.')) {
        const why = e.text.replace(/^mail\.[a-z]+: (refused: )?/, '');
        if (e.text.startsWith('mail.setup:')) this._setup.set({ kind: 'refused', why });
        else this._error.set(why);
        return;
      }
      if (e.type === 'mail.checked' && e.ws === this.workspaces.active()) {
        this._check.set({ kind: 'done', ok: e.ok, text: e.text });
        return;
      }
      if (e.type !== 'mail.account' || e.ws !== this.workspaces.active()) return;
      this._mailbox.set(e.mailbox ?? null);
      this._private.set(e.private);
      this._loaded.set(true);
      this._error.set(null);
      if (this._setup().kind === 'sending') this._setup.set({ kind: 'done' });
    });

    effect(() => {
      const ws = this.workspaces.active();
      const connected = this.conn.state() === 'connected';
      this._mailbox.set(null);
      this._loaded.set(false);
      this._private.set(false);
      this._check.set({ kind: 'idle' });
      if (connected && ws) this.show(ws);
    });
  }

  /** Request the mailbox of ws (default: the active workspace). */
  show(ws?: string): void {
    const target = ws ?? this.workspaces.active();
    if (!target) return;
    this.conn.send({ cmd: 'mail.show', ws: target });
  }

  /**
   * Set the mailbox up, or edit it. One with a password is refused here, without sending anything, in
   * demo mode and on a connection the daemon said is not private.
   */
  setup(form: MailForm): void {
    const ws = this.workspaces.active();
    if (!ws) return;
    if (form.password && this.demo()) {
      this._setup.set({ kind: 'refused', why: 'Sample data keeps no passwords, so nothing was sent.' });
      return;
    }
    if (form.password && !this._private()) {
      this._setup.set({ kind: 'refused', why: NOT_PRIVATE_MAIL });
      return;
    }
    this._setup.set({ kind: 'sending' });
    this.conn.send({
      cmd: 'mail.setup',
      ws,
      user: form.user,
      from: form.from || undefined,
      imap: form.imap || undefined,
      smtp: form.smtp || undefined,
      password: form.password || undefined,
    });
  }

  /** Forget the last setup's outcome, as a form that opens again starts afresh. */
  resetSetup(): void {
    this._setup.set({ kind: 'idle' });
  }

  /** Log in to the mailbox as it is configured. */
  check(): void {
    const ws = this.workspaces.active();
    if (!ws) return;
    this._check.set({ kind: 'checking' });
    this.conn.send({ cmd: 'mail.check', ws });
  }

  /** Remove the mailbox: its account and both passwords. */
  remove(): void {
    const ws = this.workspaces.active();
    if (!ws) return;
    this._error.set(null);
    this.conn.send({ cmd: 'mail.remove', ws });
  }
}

/** Why a password is not sent from here: the same reason the daemon gives. */
export const NOT_PRIVATE_MAIL =
  'This connection is neither encrypted nor from the home network, so the password would cross the internet in ' +
  'clear. Set the mailbox up from the home network, on the machine nocturn runs on (nocturn mail setup), or reach ' +
  'nocturn over TLS.';
