---
type: overview
---

# Library

The Library is the catalog of extensions every nocturn can install from: skills, plugins and MCP
servers, each with what it may reach shown before you install it.

<div class="n-shots">
  <Shot name="library" alt="The Library: shelves from Everyday to Developer and a Featured row of cards, each with its kind, a widget preview or an example question, and Signed." caption="The Library in demo mode, with sample entries." />
  <Shot name="library-entry" alt="A Library entry's page: what it can do, what it may reach, its widgets, what you need, and Install into main." />
</div>

<Ask q="Summarize https://example.com/article. (with the summarize-url skill)">
The skill tells the assistant how to do it well; fetching the page still asks, as any <code>http_read</code> does.
</Ask>

<Ask q="What changed in my GitHub issues this week? (with the GitHub MCP server)">
The server's tools run with your sign-in. One that only reads is allowed in chats; one that changes something asks.
</Ask>

<Ask q="What is in my inbox from Bob? (with the Gmail plugin)">
The plugin's code runs in the sandbox and may only read; its Google sign-in is added on the way out, for <code>gmail.googleapis.com</code> only.
</Ask>

## Three kinds

| Kind | What it is | What it may do on its own |
|---|---|---|
| **Skill** | instructions the assistant follows, a `SKILL.md` | nothing: it only shapes how the assistant uses the tools it has |
| **Plugin** | JavaScript that runs in nocturn's WebAssembly sandbox | call only the tools its manifest names, reach only its hosts; each call still meets your permission tree |
| **MCP server** | a service nocturn connects to over HTTPS | each of its tools is a place in your tree; in a chat, one that can change something asks first |

An entry can be a plugin and a skill at once: the skill teaches the assistant its tools.

## What it gives you

- **Signed entries.** Every entry of the published catalog carries an Ed25519 signature by a key
  compiled into nocturn; a changed entry is refused, and so is an older one than you saw before.
- **Read before you install.** An entry's page says what it can do, what it may reach, which secrets
  go where, and what you need to supply.
- **Safe defaults after install.** A plugin's tools are allowed in chats; an MCP server's ask unless
  the server marks them read-only. Agents, voice and devices get none of them.
- **Removed cleanly.** Removing an extension deletes its folder and token and takes back what was
  answered for it.
- **Your own catalog, if you want.** `NOCTURN_CATALOG_URL` points at another catalog, a file on this
  machine, or `off`.

## How it works

```mermaid
sequenceDiagram
    participant A as App
    participant D as Daemon
    participant C as Catalog
    D->>C: fetch catalog.json
    Note over D: check each signature
    A->>D: Install into main
    D->>D: write extensions/name/
    Note over D: reload the workspace
    D-->>A: installed, left to do
```

The daemon fetches the catalog (at most every 15 minutes, pull down to refresh), checks every
entry's signature, and writes an installed entry into `extensions/<name>/` of the workspace. An
entry from a catalog on this machine needs no signature.

## Install an entry

1. Open **Extensions** and switch to the **Library** tab.
2. Find it on a shelf, or choose **What it is** and type into **Search the Library**.
3. Open it and read **What it can do**, **What it may reach** and **What you need**.
4. Tap **Install into main** (your active workspace).
5. Finish what its page lists under **Left to do**: a sign-in, a token
   ([Give a server its token](../control/secrets/give-a-server-its-token.md)) or a setting.

To update an entry, remove it on its page (**Remove from main**) and install it again.

## What is in the catalog

Skills such as `daily-brief`, `proofread`, `summarize-url` and `home-assistant`; MCP servers such as
`github`, `linear`, `notion`, `sentry` and `cloudflare`; and the plugin `gmail` (read-only).
The catalog is generated from `catalog/` in the repository into
[`catalog.json`](https://efuturetoday.github.io/nocturn/catalog.json).

## Explore extensions

<CardGrid :cols="4">
  <Card title="Skills" href="/extend/skills">
    Teach the assistant a way of working, in Markdown.
  </Card>
  <Card title="Plugins" href="/extend/plugins">
    New tools in JavaScript, sandboxed, with only the hosts they declare.
  </Card>
  <Card title="MCP servers" href="/extend/mcp-servers">
    Connect a remote service by its address, with a token or a sign-in.
  </Card>
  <Card title="Widget templates" href="/extend/widget-templates">
    Ship widgets for Home with a plugin.
  </Card>
</CardGrid>

## Related

- [Configuration](../run/configuration.md#ssh-library-and-logs): `NOCTURN_CATALOG_URL`, `NOCTURN_CATALOG_DEV_KEY`
- [Permissions](../control/permissions/index.md)
