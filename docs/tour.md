# A quick tour

This page explains the parts of nocturn in a paragraph each: what they are and why they work the way
they do. In the app, each lives in the drawer (swipe from the left edge) or in Settings.

## Chat

A chat is a conversation in one workspace, kept as a file in its `chats/` folder, so the app, the
browser UI and the terminal (`nocturn` with no command) all see the same ones. The model answers or
proposes a tool call; each call shows in the chat as a log line you can open to see its arguments
and result. A turn keeps running when your phone locks. The assistant can show charts, tables and
diagrams, look at pictures and voice notes you send, and set itself a reminder to come back later
([`wake`](reference/tools.md#wake)). Each chat has its own model preset and reasoning effort.

## Inbox and approvals

When a call needs your yes, a sheet asks a question the app writes from the action itself
("Read from example.com?"), never from the model's words. Deny with a tap; allow by holding the
button, so a stray touch cannot. **Remember** decides how long a yes counts: *Once*, *for a while*
(that chat, two hours by default) or *Always* (every chat, for that tool and target). A no is never
remembered. The **Inbox** keeps what waits on you (approvals, drafts, watches to accept, new devices
asking to pair) and what happened, and a push reaches you when no app is open.

## Work items and drafts

**Work** holds what should outlive a chat: notes, tasks with reminders, questions for you, recipes,
and drafts, in lists and collections shared by every device. A **draft** is an action an agent
wanted to take while nobody was watching: instead of waiting, the call is parked with everything it
would do, for you to edit, hold to send, reject, or send back with a line ("shorter"). A mail draft
shows its recipients, body and attachments, so what you approve is exactly what goes.

## The permission tree

Every workspace has one table that decides everything: rows are **places** (each tool, each target
under it such as a host, a path, a mail address or an SSH host, each secret), columns are
**holders** (you in a chat, voice, each agent, each paired device, each widget, an extension's own
code), cells are **allow**, **ask** or **off**. Off means the tool does not exist for that holder.
Reading your own files is allowed; reaching the network, changing files, sending mail and running
commands ask by default; agents and devices start with nothing. The model cannot see or change the
table, so no text it reads can talk it past it. Change a cell in **Permissions** or with
[`nocturn perms`](reference/cli.md#perms); every tool's defaults are in [Built-in tools](reference/tools.md).

## Extensions and the Library

What nocturn can do grows by **extensions**, one folder each under the workspace's `extensions/`. A
**skill** is written instructions (a `SKILL.md`) and grants nothing. A **plugin** is JavaScript that
runs in a WebAssembly sandbox and gets only the tools, hosts and secrets its `plugin.json` declares.
An **MCP server** is a remote service whose tools nocturn calls over HTTPS. Install them from the
**Library** in **Extensions**, which shows what each declares before you accept, including what a
chat may then call: a plugin's tools freely, a server's after asking unless the server marks the tool
read-only. The default catalog is published from this repository and every entry is signed. SSH, Mail and Vaultwarden are
built in, each listing its connections (hosts, the mailbox, secret sources) on its page.
See [How to connect an MCP server](how-to/connect-an-mcp-server.md) and
[How to write a plugin or a widget template](how-to/write-a-plugin.md).

## Secrets and the vault

Tokens, passwords and keys live in an encrypted vault per workspace (or stay in your Vaultwarden and
are mirrored), unlocked by `NOCTURN_MASTER_PASSPHRASE`. The model never sees a value: it names a
secret by its alias, and nocturn puts the value into the request at the boundary, only for the host
the secret belongs to. What goes out is scanned for stored secrets, and what comes back has them
redacted. A secret's value travels to the daemon only over a private connection (this machine, the
home network, or TLS). See [How to give a server its token](how-to/give-a-server-its-token.md).

## Automations

An **agent** is a Markdown file (`agents/<name>/agent.md`) with a brief and a few settings: a cron
schedule, the tools it asks for. Asking gives it nothing; you accept its request in the app (or with
[`nocturn agent accept`](reference/cli.md#agent)), and it runs in its own column of the tree. When a
scheduled run hits something that asks, it leaves a draft and carries on. Agents are listed under
**Automations**. A **watch** needs no model: one read-only tool call on a schedule, a condition, and
an action such as a notification ("tell me when the parcel's status changes"). One the assistant
makes runs only after you accept what it calls and does: **Review** in the Inbox, or under
**Watches** on the work item it follows, then hold to accept or reject it.

## Home widgets

The **Front panel** on Home shows live widgets: fuel prices, departures, the weather. A widget is a
read-only tool call on a schedule plus a way to draw the answer (a number, rows, a chart, a status),
so it refreshes without a model. Add one with **New widget**, or ask for one in a chat; it asks once,
when it is made, and then runs on what you accepted. Plugins bring widget templates.

## Voice

Experimental. Tap **Talk live** to speak with nocturn from the app, or use an ESP32 satellite
speaker in a room (firmware in `satellite/`). A spoken session has its own column with read-only and
self-addressed tools by default: a speaker hears whoever is in the room, so nothing it hears can
approve anything; questions go to your phone.

## Workspaces

A workspace is a folder under `nocturn-data/workspaces/`, and the folder is the whole thing: chats,
agents, extensions, permissions, work, memory, vault. Each has its own vault key and its own tools,
so the workspace for a client's servers has no way to the family's mailbox. Create, switch and
delete them in **Settings → Workspaces**; back one up by copying its folder (with
`nocturn-data/master.salt`).

## Also there

Memory: notes the assistant keeps about you (writing one asks). Knowledge: a search over the
documents in the workspace's `mnt/knowledge/` folder, when an embedding endpoint is available. Files:
the assistant reads and writes only inside the workspace's `mnt/` folder. SSH: commands on your
servers, asked per host and command. Pictures from an image model, when you configure one.

How it fits together, and what it defends against: [How nocturn works](how-it-works.md).
