---
type: overview
---

# Permissions

Permissions is the table that decides, for every chat, agent and device, which tools may run, which
ask, and which do not exist.

<div class="n-shots">
  <Shot name="permissions" alt="Permissions on a phone: the Chat column with 18 allow, 12 ask and 2 off, and the built-in tools with their hosts and paths, each ending in its cell." />
  <Shot name="permissions-matrix" wide alt="Permissions on a desktop: one row per place, columns for Chat, Voice, agents, widgets and watches, devices and extensions." />
</div>

<Ask q="What does https://nas.home.example/status say?">
With <code>*.home.example</code> allowed under <code>http_read</code> for chats, the page is read without a question.
</Ask>

<Ask q="Post the release notes to api.github.com.">
With <code>http_write</code> set to <strong>Always ask</strong>, the sheet asks every time and offers no <strong>Always</strong>, whatever was answered before.
</Ask>

<Ask q="Clean up the old exports folder. (from an MCP client such as Claude Desktop)">
The client's column has <code>file_remove</code> off, so the tool does not exist for it, and nothing is deleted.
</Ask>

## What it gives you

- **One table per workspace.** Rows are places (tools, their targets, secrets), columns are holders,
  cells are **allow**, **ask** or **off**. Nothing else decides.
- **Out of the model's reach.** The model cannot read or change the table. Off means the tool is not
  even shown to it.
- **Safe defaults.** Reading your files is allowed; reaching the network, writing files, sending mail
  and running commands ask. Agents and devices start with nothing.
- **Allow is never inherited.** A tool a server adds later starts at ask, not at the server's allow.
- **Every cell says why.** Set by you, set by your answer in a chat, timed until a time, inherited,
  or the default.
- **The same from the terminal.** `nocturn perms` shows and edits the same table.

## How it works

```mermaid
sequenceDiagram
    participant C as Chat
    participant T as Tree
    participant P as Phone
    C->>T: http_read nas
    Note over T: *.home.example<br/>allow
    T-->>C: runs
    C->>T: http_write github
    Note over T: http_write<br/>ask, locked
    T->>P: Send data?
    P-->>T: hold to allow
    T-->>C: runs once
```

A call is decided in its holder's column. A rule at the exact place decides; above it, off and ask
carry down and allow does not. When several patterns match, the strictest wins. The full rules are
in [The permission tree](../../start/fundamentals/permission-tree.md).

## Explore permissions

<CardGrid :cols="3">
  <Card title="Your first approval" href="/control/permissions/first-approval">
    Allow a host always, find the rule it left, and take it back.
  </Card>
  <Card title="Allow a tool for an agent" href="/control/permissions/allow-a-tool-for-an-agent">
    Grant an agent's request, or set one cell by hand.
  </Card>
  <Card title="Make a tool always ask" href="/control/permissions/make-a-tool-always-ask">
    Lock a place so no answer can keep an allow there.
  </Card>
  <Card title="Review what you allowed" href="/control/permissions/review-what-you-allowed">
    Filter for changed, timed and allowed cells, and end them.
  </Card>
  <Card title="Permission reference" href="/control/permissions/reference">
    Every holder, cell, origin and pattern syntax.
  </Card>
  <Card title="Built-in tools" href="/control/permissions/tools">
    Every tool with its defaults, generated from the code.
  </Card>
</CardGrid>

## Related

- [Approvals](../approvals/index.md)
- [Troubleshooting permissions](troubleshooting.md)
- [`nocturn perms`](../../run/cli.md#nocturn-perms)
