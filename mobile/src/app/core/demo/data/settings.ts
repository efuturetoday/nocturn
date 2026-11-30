/**
 * The household and its settings: the workspaces, the MCP accounts, the paired devices, the
 * connections of the built-in extensions (the SSH key and the host key the workspace trusts, the
 * mailbox, the Vaultwarden source with the providers there are), and this device's presence — and the
 * commands that list and change them.
 *
 * Everything time-shaped is derived from a `now` handed in, never from a literal, so the devices
 * read as "last seen today" whenever the app is opened.
 */

import type {
  Account,
  Device,
  Mailbox,
  SecretSource,
  SourceProvider,
  SSHHost,
  SSHKey,
  Workspace,
} from '../../protocol/nocturn-protocol';
import type { DemoContext, DemoDomain } from '../demo-domain';

const HOUR = 60 * 60_000;
const DAY = 24 * HOUR;

const iso = (t: number): string => new Date(t).toISOString();

export const DEMO_WORKSPACE: Workspace = { name: 'main', title: 'main', default: true };

/** The workspaces the demo starts with. A fresh array per call — the domain mutates its own. */
export function demoWorkspaces(): Workspace[] {
  return [{ ...DEMO_WORKSPACE }];
}

export function demoAccounts(): Account[] {
  return [
    { server: 'github', connected: true },
    { server: 'linear', connected: false },
  ];
}

/** The SSH host key the demo workspace trusts: the NAS on its own port, approved by the backup agent's
    first command. */
export function demoSSHHosts(now: number): SSHHost[] {
  return [
    {
      host: 'nas.home.example:2222',
      type: 'ssh-ed25519',
      fingerprint: 'SHA256:Lm4Rt8wQz2Ny6Pv0Bk5Hs9Jd3Fc7Ga1Xe8Ui2Oy4Tq0',
      added: iso(now - 3 * DAY),
      by: 'agent:backup',
    },
  ];
}

/** The SSH key the demo logs in to the NAS with, kept in nocturn's vault. */
export function demoSSHKeys(): SSHKey[] {
  return [{ alias: 'vault/nas-admin', source: 'vault', logins: ['admin@nas.home.example:2222'] }];
}

/** The demo workspace's mailbox. */
export function demoMailbox(): Mailbox {
  return {
    user: 'ich@home.example',
    from: 'ich@home.example',
    imap: 'imap.home.example:993',
    smtp: 'smtp.home.example:587',
    imapPassword: true,
    smtpPassword: true,
  };
}

/** The providers a source can be of, as the daemon declares them (internal/secret/provider): only
    Vaultwarden so far. */
export function demoSourceProviders(): SourceProvider[] {
  return [
    {
      type: 'bitwarden',
      title: 'Vaultwarden',
      description: 'One collection of a Vaultwarden or Bitwarden server; every item in it becomes a secret.',
      settings: {
        type: 'object',
        properties: {
          url: {
            type: 'string',
            format: 'uri',
            title: 'Server',
            description: 'https, or http to this machine only: the credentials cross it.',
          },
          collection: {
            type: 'string',
            title: 'Collection',
            description: 'Its name or id. Every item in it becomes a secret.',
            maxLength: 200,
          },
          organization: {
            type: 'string',
            title: 'Organisation',
            description: 'Only when the collection’s name is not unique across your organisations.',
            maxLength: 200,
          },
        },
        required: ['url', 'collection'],
        order: ['url', 'collection', 'organization'],
      },
      credentials: {
        type: 'object',
        properties: {
          client_id: {
            type: 'string',
            title: 'API key client ID',
            description: 'user.… — web vault → Settings → Security → Keys → View API key.',
          },
          client_secret: { type: 'string', title: 'API key client secret' },
          email: { type: 'string', title: 'Account email' },
          master_password: {
            type: 'string',
            title: 'Master password',
            description: 'Give nocturn a user of its own, with read access to this one collection.',
          },
        },
        required: ['client_id', 'client_secret', 'email', 'master_password'],
        order: ['client_id', 'client_secret', 'email', 'master_password'],
      },
      pinned: ['url'],
      nameFrom: ['url', 'collection'],
    },
  ];
}

/** The workspace's secret source: the household's Vaultwarden ("vault-home"), synced a few minutes ago
    with one item it cannot read (an upgraded personal vault's encryption). */
export function demoSecretSources(now: number): SecretSource[] {
  return [
    {
      name: 'vault-home',
      type: 'bitwarden',
      settings: { url: 'https://vault.home.example', collection: 'nocturn', organization: 'Household' },
      syncSeconds: 300,
      credentials: true,
      state: 'connected',
      lastSync: iso(now - 3 * 60_000),
      items: 6,
      secrets: 7,
      skipped: [
        {
          id: '5d0c1a7e-93b2-4e4f-8f1d-2a6b9c0e4d11',
          reason: 'EncString type 7 (COSE, written by upgraded personal vaults) is not implemented',
        },
      ],
    },
  ];
}

/** A duration as the app sends it ("5m", "1h", "45s") in seconds. */
function demoSeconds(d: string): number {
  const n = parseInt(d, 10);
  return d.endsWith('h') ? n * 3600 : d.endsWith('m') ? n * 60 : n;
}

/** The id the demo reports as the device the connection belongs to (`device.list`'s `self`). */
export const DEMO_SELF_DEVICE = 'dv-phone';

/**
 * The household's devices: this phone, a browser, the command line and two remote agents — every class a
 * household has from the first day, so the page shows the three ways a row reads ("this device",
 * another device, the command line whose forget rotates rather than revokes), and the permission tree
 * has more than one device to fold into its Devices column.
 */
export function demoDevices(now: number): Device[] {
  return [
    {
      id: DEMO_SELF_DEVICE,
      name: 'iPhone',
      class: 'app',
      platform: 'ios',
      added: iso(now - 21 * DAY),
      lastUsed: iso(now),
    },
    {
      id: 'dv-browser',
      name: 'Firefox on the laptop',
      class: 'web',
      platform: 'web',
      added: iso(now - 9 * DAY),
      lastUsed: iso(now - 2 * DAY),
    },
    {
      id: 'dv-cli',
      name: 'nocturn on the desktop',
      class: 'tool',
      added: iso(now - 30 * DAY),
      lastUsed: iso(now - 5 * HOUR),
    },
    {
      id: 'dv-remote',
      name: 'claude-desktop',
      class: 'agent',
      added: iso(now - 4 * DAY),
      lastUsed: iso(now - DAY),
    },
    {
      id: 'dv-cursor',
      name: 'cursor',
      class: 'agent',
      added: iso(now - 2 * DAY),
      lastUsed: iso(now - 6 * HOUR),
    },
  ];
}

export function settingsDomain(ctx: DemoContext): DemoDomain {
  let workspaces = demoWorkspaces();
  const accounts = demoAccounts();
  let devices = demoDevices(ctx.now());
  let sshHosts = demoSSHHosts(ctx.now());
  const sshKeys = demoSSHKeys();
  let secretSources = demoSecretSources(ctx.now());
  let mailbox: Mailbox | null = demoMailbox();

  /** The sources as the daemon lists them. The demo connection counts as private, so the add form
      shows whole; an add is refused anyway, and the app sends none in demo mode. */
  function sendSecretSources(ws: string): void {
    ctx.soon({ type: 'secretsource.list', ws, items: secretSources.map((s) => ({ ...s })), private: true });
  }

  function sendSSH(ws: string): void {
    ctx.soon({
      type: 'sshhost.list',
      ws,
      items: sshHosts.map((h) => ({ ...h })),
      keys: sshKeys.map((k) => ({ ...k })),
    });
  }

  /** The mailbox as the daemon shows it; the demo connection counts as private, as for the sources. */
  function sendMailbox(ws: string): void {
    ctx.soon({ type: 'mail.account', ws, mailbox: mailbox ? { ...mailbox } : undefined, private: true });
  }

  // ── workspaces ─────────────────────────────────────────────────────────────

  /**
   * The set is real: create, rename and delete move it and the list is answered from it, so the
   * management page works under review instead of looking broken. What is NOT modelled is a second
   * workspace's CONTENTS — chats, agents and reminders stay bound to `main` — so a workspace created
   * here reads as empty. That is the honest picture of a new workspace, and it keeps this daemon a
   * script rather than a second implementation.
   *
   * Two refusals are worth reproducing, because they are the ones a reviewer will trip over and both
   * come from the daemon's own rules: a duplicate name, and deleting the default.
   */
  function sendWorkspaces(): void {
    ctx.soon({ type: 'workspace.list', items: workspaces.map((w) => ({ ...w })) });
  }

  function createWorkspace(name: string, title?: string): void {
    if (workspaces.some((w) => w.name === name)) {
      ctx.soon({ type: 'error', text: `workspace "${name}" already exists` });
      return;
    }
    workspaces = [...workspaces, { name, title: title || name }].sort((a, b) => a.name.localeCompare(b.name)); // the daemon sorts by name; a reshuffling set is unreadable
    sendWorkspaces();
  }

  function renameWorkspace(name: string, title: string): void {
    // An empty title clears the override and the folder name shows again — the daemon's rule.
    workspaces = workspaces.map((w) => (w.name === name ? { ...w, title: title || w.name } : w));
    sendWorkspaces();
  }

  function deleteWorkspace(name: string): void {
    if (name === DEMO_WORKSPACE.name) {
      ctx.soon({
        type: 'error',
        text: `workspace "${name}" cannot be deleted — it is the default and is recreated at startup`,
      });
      return;
    }
    workspaces = workspaces.filter((w) => w.name !== name);
    sendWorkspaces();
  }

  // ── devices ────────────────────────────────────────────────────────────────

  function sendDevices(): void {
    ctx.soon({ type: 'device.list', devices: devices.map((d) => ({ ...d })), self: DEMO_SELF_DEVICE });
  }

  /**
   * Forget a device the way the daemon does, and broadcast the roster that is left. The command line
   * is the one row that heals — the daemon writes it a fresh credential at once — so it stays, added
   * anew. Signing THIS device out is refused in words: the real path closes the socket with 4401 and
   * sends the app back to pairing, and there is no daemon here to hold a bearer or to close anything.
   */
  function forgetDevice(id: string): void {
    if (id === DEMO_SELF_DEVICE) {
      ctx.soon({ type: 'error', text: 'Signing this device out is unavailable in demo mode.' });
      return;
    }
    const added = iso(ctx.now());
    devices = devices.flatMap((d) => (d.id !== id ? [d] : d.class === 'tool' ? [{ ...d, added }] : []));
    sendDevices();
  }

  return {
    handle(cmd) {
      switch (cmd.cmd) {
        case 'workspace.list':
          sendWorkspaces();
          return true;
        case 'workspace.create':
          createWorkspace(cmd.name, cmd.title);
          return true;
        case 'workspace.rename':
          renameWorkspace(cmd.name, cmd.title);
          return true;
        case 'workspace.delete':
          deleteWorkspace(cmd.name);
          return true;
        case 'auth.list':
          ctx.soon({ type: 'auth.accounts', ws: ctx.ws, accounts });
          return true;
        case 'auth.begin':
          // Never open an external browser during a review — and there is no daemon to hold a token.
          ctx.soon({
            type: 'auth.done',
            server: cmd.server,
            ok: false,
            error: 'Connecting accounts is unavailable in demo mode.',
          });
          return true;
        case 'auth.callback':
        case 'presence.set':
          return true; // nothing to report
        case 'device.list':
          sendDevices();
          return true;
        case 'device.forget':
          forgetDevice(cmd.id);
          return true;
        case 'sshhost.list':
          sendSSH(cmd.ws);
          return true;
        case 'sshhost.forget':
          sshHosts = sshHosts.filter((h) => h.host !== cmd.host);
          sendSSH(cmd.ws);
          return true;
        case 'mail.show':
          sendMailbox(cmd.ws);
          return true;
        case 'mail.setup':
          if (cmd.password || !mailbox) {
            // Sample data keeps no passwords: a setup with one is refused, as the app never sends one here.
            ctx.soon({ type: 'error', text: 'mail.setup: Setting a password is unavailable in demo mode.' });
            return true;
          }
          mailbox = {
            ...mailbox,
            user: cmd.user,
            from: cmd.from || cmd.user,
            imap: cmd.imap ?? mailbox.imap,
            smtp: cmd.smtp ?? mailbox.smtp,
          };
          ctx.schedule(400, () => sendMailbox(cmd.ws));
          return true;
        case 'mail.check':
          ctx.schedule(500, () =>
            ctx.emit({
              type: 'mail.checked',
              ws: cmd.ws,
              ok: !!mailbox,
              text: mailbox ? 'logged in; the newest message listed' : 'there is no mailbox',
            }),
          );
          return true;
        case 'mail.remove':
          mailbox = null;
          sendMailbox(cmd.ws);
          return true;
        case 'secretsource.providers':
          ctx.soon({ type: 'secretsource.providers', items: demoSourceProviders() });
          return true;
        case 'secretsource.list':
          sendSecretSources(cmd.ws);
          return true;
        case 'secretsource.add':
          // No vault here to hold them, and sample data is not where credentials go: refused, kept nowhere.
          ctx.soon({ type: 'error', text: 'secretsource.add: Adding a source is unavailable in demo mode.' });
          return true;
        case 'secretsource.update': {
          // No credential in it, so the sample source takes it; a new server would need them.
          const url = cmd.settings?.['url'];
          if (url !== undefined && secretSources.some((s) => s.name === cmd.name && s.settings['url'] !== url)) {
            ctx.soon({ type: 'error', text: 'secretsource.update: a new server needs the credentials again' });
            return true;
          }
          secretSources = secretSources.map((s) => {
            if (s.name !== cmd.name) return s;
            const sync = cmd.sync ? demoSeconds(cmd.sync) : s.syncSeconds;
            const settings = { ...s.settings };
            for (const [k, v] of Object.entries(cmd.settings ?? {})) {
              if (v) settings[k] = v;
              else delete settings[k];
            }
            return { ...s, name: cmd.newName ?? s.name, settings, syncSeconds: sync };
          });
          sendSecretSources(cmd.ws);
          return true;
        }
        case 'secretsource.remove':
          secretSources = secretSources.filter((s) => s.name !== cmd.name);
          sendSecretSources(cmd.ws);
          return true;
        case 'secretsource.sync':
          secretSources = secretSources.map((s) => (s.name === cmd.name ? { ...s, lastSync: iso(ctx.now()) } : s));
          ctx.schedule(600, () => sendSecretSources(cmd.ws));
          return true;
      }
      return false;
    },
  };
}
