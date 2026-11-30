import { Injectable, computed, inject } from '@angular/core';
import { MailService } from '../../../core/services/mail.service';
import { SecretSourceService } from '../../../core/services/secret-source.service';
import { SshHostService } from '../../../core/services/ssh-host.service';
import type { Signal } from '../../../shared/ui';
import { sshHostRows } from './ssh';

/** A built-in extension as the Extensions list shows it: what it is, its connections in a few words,
    and how they stand. */
export interface BuiltInRow {
  /** Its page under /app/extensions/built-in. */
  path: string[];
  title: string;
  /** Its connections, or what it is when it has none. */
  sub: string;
  cell?: { state: Signal; word: string; hollow?: boolean };
}

/**
 * The extensions nocturn is built with (model.md: an Extension is a kind, its connections under it):
 * SSH with its hosts, Mail with its mailbox, and one per secret-source provider the daemon names
 * (Vaultwarden with its sources). Each has a page like an installed extension's, which lists its
 * connections with add, edit and remove; nothing else in the app manages them.
 */
@Injectable({ providedIn: 'root' })
export class BuiltInExtensions {
  private readonly ssh = inject(SshHostService);
  private readonly mail = inject(MailService);
  private readonly sources = inject(SecretSourceService);

  readonly rows = computed<BuiltInRow[]>(() => {
    const hosts = sshHostRows(this.ssh.keys(), this.ssh.hosts());
    const mailbox = this.mail.mailbox();
    const rows: BuiltInRow[] = [
      {
        path: ['ssh'],
        title: 'SSH',
        sub: hosts.map((h) => h.host).join(', ') || 'Commands on your servers, with a key you keep',
        cell: this.ssh.loaded() ? count(hosts.length, 'host') : undefined,
      },
      {
        path: ['mail'],
        title: 'Mail',
        sub: mailbox?.user ?? 'Reads and sends mail of one mailbox',
        cell: this.mail.loaded()
          ? mailbox
            ? { state: 'allow', word: 'Set up' }
            : { state: 'off', word: 'None', hollow: true }
          : undefined,
      },
    ];
    for (const p of this.sources.providers()) {
      const mine = this.sources.sources().filter((s) => s.type === p.type);
      const failing = mine.some((s) => s.state === 'rejected' || s.state === 'error');
      rows.push({
        path: ['source', p.type],
        title: p.title,
        sub: mine.map((s) => s.name).join(', ') || p.description || 'A store of secrets',
        cell: !this.sources.loaded()
          ? undefined
          : failing
            ? { state: 'danger', word: 'Failing' }
            : count(mine.length, 'source'),
      });
    }
    return rows;
  });
}

/** "2 hosts", lit when there are any. */
function count(n: number, noun: string): BuiltInRow['cell'] {
  if (!n) return { state: 'off', word: 'None', hollow: true };
  return { state: 'allow', word: `${n} ${noun}${n === 1 ? '' : 's'}` };
}
