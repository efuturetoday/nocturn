---
type: overview
---

# Workspaces

A workspace is one folder that holds everything an assistant knows and may do: its chats, agents,
extensions, permissions, work, memory and vault.

<div class="n-shots">
  <Shot name="workspaces" alt="Settings › Workspaces: the workspace main, active and default, and New workspace." />
  <Shot name="workspace-new" alt="The sheet New workspace: Name, Display name and Create." />
</div>

<Ask q="What did the plumber write last week? (in the workspace family)">
The search runs in <code>family</code>'s mailbox. A workspace without a mailbox has no mail tools at all.
</Ask>

<Ask q="Restart the web server for Acme. (in the workspace clients)">
<code>ssh_exec</code> uses the keys and the trusted hosts of <code>clients</code>; nothing of <code>family</code> is in reach.
</Ask>

<Ask q="Use the router-admin login. (in a workspace without it)">
The secret does not exist there: each workspace has its own vault, and a secret is offered only where it is kept.
</Ask>

## What it gives you

- **One folder is the whole thing.** `nocturn-data/workspaces/<name>/`: copy it to back it up.
- **Separate vaults.** Each workspace's vault has a key of its own, derived from its name.
- **Separate tools.** Extensions, the mailbox, SSH keys and the permission tree are per workspace, so
  the one for a client's servers has no way to the family's mail.
- **Switch per device.** Each phone or browser chooses its active workspace; the others are
  untouched.
- **Nothing to restart.** Workspaces are created, renamed and deleted while the daemon runs.

## How it works

```mermaid
sequenceDiagram
    participant A as App
    participant D as Daemon
    participant W as workspaces/family
    A->>D: a command, ws: family
    D->>W: its tree, its vault
    W-->>D: the answer
    D-->>A: the answer
```

Every command the app sends names its workspace, and the daemon answers from that folder alone. On
the command line, `-w <name>` chooses it; the default is `main`, which is always there.

## Create one

1. Open **Settings › Workspaces** and tap **New workspace**.
2. **Name**: lowercase letters, digits, `-` and `_`, starting with a letter or digit, such as `work`.
   It is the folder's name and the input to the vault key: it never changes.
3. **Display name** (optional): a label you can change any time.
4. Tap **Create**.

Switch to it from the drawer: tap the workspace at the top, then pick it. **Manage workspaces** opens
the list.

## Rename or delete one

On a workspace's page, change **Title** and tap **Save title**: only the label changes. **Delete
workspace** moves the folder to `workspaces/.trash/<name>-<time>`, with its chats, notes and vault;
nocturn stops serving it at once. `main` cannot be deleted: it is created again at start.

## Back one up

Copy `nocturn-data/workspaces/<name>/` together with `nocturn-data/master.salt`, and keep the
passphrase apart. Never rename the folder: its encrypted files are keyed to the name.

## What is inside

| File | What it holds |
|---|---|
| `workspace.json` | its title and settings ([Configuration](configuration.md#workspace-json)) |
| `permissions.json` | the permission tree's stored rules |
| `vault.enc`, `secrets.json` | its secrets and where each may go |
| `extensions/`, `agents/` | installed extensions, agents |
| `chats/`, `agent-runs/` | conversations |
| `work.json`, `inbox.json`, `widgets.json` | work items, the Inbox, Home's widgets and watches |
| `memory/`, `mnt/` | memory notes; the files the assistant may read and write |
| `mail/`, `ssh-hosts.json` | the mailbox, trusted SSH host keys |

The full list: [Configuration](configuration.md#a-workspace).

## Explore workspaces

<CardGrid :cols="3">
  <Card title="Configuration" href="/run/configuration">
    workspace.json, the data folder and every variable.
  </Card>
  <Card title="Permissions" href="/control/permissions/">
    Each workspace has its own tree.
  </Card>
  <Card title="Secrets" href="/control/secrets/">
    Each workspace has its own vault.
  </Card>
</CardGrid>

## Related

- [Homelab checklist](../start/homelab-checklist.md#back-it-up)
- [CLI: nocturn ls](cli.md#nocturn-ls)
