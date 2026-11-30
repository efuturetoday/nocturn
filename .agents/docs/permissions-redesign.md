# Permissions as one tree

> Status: **accepted** as ADR-29; steps 1–3, 5 and 6 of section 8 are built, and step 4 in the
> terminal (`nocturn perms`, the inspector) and in the app's protocol (`permission.*`, `agent.request`,
> `agent.accept`; the app's screens are to come; `permissions.md` describes what runs). Replaces the earlier drafts in this file (holders and lifetimes, tasks,
> `net.read`/`net.write`; see git history and section 9). ADR-28 keeps the secret providers.

## 1. What has to hold

- **R1:** "Install xyz on my homelab" from a chat, without approving every step.
- **R2:** Unattended runs are stricter than a chat.
- **R3:** The model never sees a credential.
- **R4:** Credentials a skill or plugin brings are consented to at installation and then work.
- **R5:** One mechanism, no special cases.
- **R6:** The owner is in full control: every rule that decides anything is visible and editable in
  one place, and nothing decides that the owner cannot see.

## 2. Today: six places decide, two of them invisible

| what | where | visible to the owner |
|---|---|---|
| a Kind's rule per mode (attended, unattended, voice) | `kinds.Spec` in code | no |
| remembered answers, one pool for every surface | `grants.json` | partly (a list in the app) |
| which tools an agent has, and whether it may ask | agent frontmatter `tools:`, `autonomy:` | as a file |
| which tools a remote agent may call | `mcp-server.json` | as a file |
| which tools voice has | the voice cage, in code | no |
| where a credential rides | the extension's declaration | at install |

Two questions are kept apart in code, *which* tools exist (`Select`, the cages) and *what* a tool may
do (the gate), but for the owner they are one question: may this happen?

## 3. The model

### The tree

One tree per workspace. A node is something that can act, or a place it acts on:

```
Workspace "Homelab"                      chat   agent:backup   remote:claude   voice
├─ Built-in
│  ├─ http_read     (target: host)
│  │  ├─ *.home.example                    ✓          ✓               ·           ·
│  │  └─ github.com                       ✓          ·               ·           ·
│  ├─ http_write    (target: host)        ?          ·               ·           ·
│  ├─ mail_send     (target: recipient)
│  │  ├─ me@…                             ✓          ✓               ·           ?
│  │  └─ (anyone else)                    ?          ·               ·           ·
│  └─ file_write    (target: path)        ?          ·               ·           ·
├─ MCP servers
│  └─ portainer
│     ├─ list_stacks                      ✓          ✓               ✓           ·
│     └─ deploy_stack                     ?          ·               ·           ·
├─ Plugins
│  └─ weather/forecast                    ✓          ✓               ·           ✓
└─ Secrets
   ├─ portainer-api → bitwarden:…   only to portainer.home.example
   └─ opnsense-api  → bitwarden:…   only to fw.home.example
```

**Columns are holders,** set by the surface that started the work, never by the model: `chat` (every
chat the owner has), one column per agent, one per remote device, `voice`, and one per extension for
what its own code does (`ext:<name>`, set by installing it or by the owner, never by an answer).

**A cell is ✓ allow, ? ask, or · off.**

- **Off means the tool does not exist for that holder:** the model is not offered it. The cage and the
  gate are the same cell, so `Select`, the voice cage and `mcp-server.json` go.
- **Ask** in `chat` asks in the chat. In an agent's column it asks out of band, on the phone; an agent
  with no `?` anywhere is what `strict` is today, so `autonomy:` goes. In `voice` it asks on the
  phone, never by a spoken yes. A remote device can never answer, only be answered for.
- **Inheritance:** an empty cell takes its parent's value, but only **off and ask are inherited.
  Allow holds only where it was set.** So a tool a server adds in an update starts at ask, never at
  the server's allow, and a server cannot grant itself anything.

### Targets

A tool may name the argument that is its target. Its node then has children, one per pattern, each
with its own cells, and **every** target in a call must pass (each address of `to`, `cc`, `bcc`;
each element of a list). A target has a type with one matcher, kept with the type and never passed by
a call site: host (`netgate`), path (`pathgate`), mail address, plain glob.

Where the target mapping comes from:
- built-in tools: their spec (today's Kind and Target)
- plugins: `plugin.json`, per tool, `"target": {"type": "host", "args": ["/url"]}`
- MCP servers: the catalog entry, or the owner sets it in the tree; nocturn proposes fields from the
  tool's `inputSchema` (`format: email`, `uri`, names like `to`, `host`, `url`)
- no mapping: the tool node has no children. Allow on it is a blank cheque, and the app says so.

MCP servers are proxied: nocturn already puts every `tools/call` through the gate before it reaches
the server (`internal/mcp`). The change is that the gate looks up the tool and its targets in the
tree instead of only the server's host. MCP's own hints (`readOnlyHint`, `destructiveHint`) are a
server's claims: they only pick the default (read-only → allow in `chat`, otherwise ask).

### How cells change

Only two ways, both visible in the tree:

1. **The owner edits the tree** in the app or the terminal. This is the only way to set allow for an
   agent, a remote device or voice.
2. **An answer on the phone** to an ask in a chat:
   - **once** changes nothing
   - **for a while** sets a timed ✓ for that chat only (shown with its chat and expiry; the time is a
     setting, default 2 hours)
   - **always** sets ✓ in the `chat` column, on the target that was asked, or on a wider pattern the
     target type offers (`*.home.example`)

   The owner can lock a node to ask ("always ask"): no answer can set ✓ there. Sending money or deleting
   a VM would be locked by default.

Defaults ship in code (today's `kinds.Spec` values become the tree's lowest layer) and show in the tree
as "default", so even those are visible and can be overridden.

A tool with a target type: Allow on the tool's own node covers **no** target. Allowing every target is
the explicit pattern `*`, so a blank cheque is always visible as one.

An agent and a remote device have **nothing by default**: no Kind's default reaches their columns.
An agent definition's `tools:` becomes a **request**: installing or editing the agent shows it as the
proposed column, and the owner accepts or changes it, like an app's permissions at install. The tree
holds what was granted.

### Secrets

A secret is a node: an alias, its source (`vault:…`, `bitwarden:…`), and the destinations it may be
sent to, matched exactly (never Bitwarden's base-domain match: for this household `home.example` is every
service). Its cells say which holders' calls may use it.

- The model sees aliases only, and only where the holder's cell is not off.
- A secret is used by a connection (an MCP server's header), by a tool call that names it
  (`http_write … as: portainer-api`), or by the code of the extension that brought it.
- Installing an extension that declares a credential sets ✓ for its own code (R4). The owner sees
  that line and can change it.
- Sources sit behind one interface, `Search` (metadata) and `Resolve` (the value, host-side, at use).
  `vault` exists; `bitwarden` comes next (ADR-28); others later, same interface.

**How a secret gets into the tree.** Three ways, none of them the model's:

1. **The Vaultwarden collection is the list.** nocturn's own account sees one collection; every item
   in it is a node, and an item taken out of it disappears with every cell on it. The owner chooses
   in Vaultwarden, where the passwords are kept anyway; nocturn mirrors.
   - Alias from the item's name (`Portainer API` → `portainer-api`), renamable in the tree.
   - Destinations from the item's URIs, exact host only. An item without a URI is shown with a
     warning and cannot be used until the owner sets a destination in the tree.
   - Starting cells: ask in `chat`, off elsewhere (allow only where set, as for tools).
   - The tree shows name, type (login, API key, SSH key), source, destinations and last use. Never a
     value, a username or a note.
   - Synced at start and then periodically, skipping the sync when the account's revision date has
     not changed (to verify against Vaultwarden 1.37.3).
2. **Installing an extension** that declares a credential creates its node, ✓ for the extension's
   own code (R4).
3. **`nocturn secret set`** puts a secret into nocturn's own vault, shown under it.

## 4. Two examples

**"Install Immich" in a chat,** with the Portainer and OPNsense MCP servers installed:

| step | node | prompt |
|---|---|---|
| read the docs on immich.app and github.com | `http_read` → host | 1 per new host, "always" ends it for good |
| list the stacks | `portainer/list_stacks` (read-only, allow) | none |
| deploy the stack | `portainer/deploy_stack` | 1: "for a while" covers the rest of the job |
| add the DNS override | `opnsense/unbound_add` | 1 |

Three to four the first time, one or two the next. The model saw neither API key.

**`mail_send` from a mail MCP server:** the catalog maps `/to`, `/cc`, `/bcc` as targets of type mail
address. `to: me@…` passes on its ✓; adding `cc: someone@else` asks, because every target must pass.

## 5. Data model

```go
type Holder string // "chat", "chat:<id>" (timed ticks), "agent:<name>", "remote:<device>", "voice"

type Cell uint8 // Unset, Off, Ask, Allow

type Rule struct {
    Node    string    // "builtin/mail_send", "mcp/portainer/deploy_stack", "secret/portainer-api"
    Target  string    // pattern under the node, "" for the node itself
    Holder  Holder
    Cell    Cell
    Until   time.Time // zero = no expiry
    Locked  bool      // answers cannot set Allow here
    Source  string    // "owner", "answer in chat <id>", "installed with <ext>", "default"
}
```

- One file per workspace, `permissions.json`, written atomically, replaces `grants.json` and
  `mcp-server.json`. Defaults are not stored; they are computed from code under the stored rules.
- `Decide(holder, node, targets) Cell` walks the tree from the target up, applying the inheritance
  rule. The gate calls it; the cage asks it for "not off".
- The tree is a view (`internal/view`), so the app and the terminal show the same thing.

## 6. What it replaces

| today | becomes |
|---|---|
| `kinds.Spec` rules per mode | defaults in the tree |
| `grants.json` | rules with a holder |
| agent `tools:`, `autonomy:` | the agent's column (`tools:` is a request) |
| `mcp-server.json` | the remote device's column |
| voice cage, `Select` | off cells |
| matchers passed at call sites | one matcher per target type |
| credential bindings | secret nodes |

## 7. Not solved

- **Exfiltration through what is allowed.** A chat that may read the homelab and send mail to the
  owner can send what it read. The tree bounds where effects go, not what data rides along.
- **Injected instructions act inside the allowed cells.** "For a while" and the per-chat tick bound it.
- **A foreign MCP server is trusted code.** It holds the key it is given and may do more than its
  arguments say. nocturn gates what the model asks of it, not what it does.
- **A tool without a target mapping** can only be allowed whole.

## 8. Order of work

1. The grant store as its own type (part of the workspace split, running now).
2. Rules with holders and the tree's `Decide`, defaults from `kinds.Spec`; migrate `grants.json`
   (every grant goes to `chat`; agents and remote lose what they borrowed). This closes today's one
   security hole, the shared pool.
3. The cage reads the tree: `mcp-server.json`, `tools:` and the voice cage migrate into columns.
4. The tree as a view, editable in the app and the terminal; answers set ticks.
5. Target mappings for plugins and MCP servers, in the catalog and in the tree.
6. Secret nodes, the source interface, the Bitwarden source.

## 9. Rejected, from the earlier drafts

- **A task approved up front:** the model cannot know at the start what it will need.
- **Typed plugins per system as the way to comfort:** existing MCP servers, proxied and gated per tool
  and target, do the same without building them.
- **Look / change as a separate bit or separate net Kinds:** read and write are already separate
  tools (`http_read`, `http_write`, `file_read`, `file_write`); the tree has a cell for each.
- **Lifetimes measured from the owner's presence, `plan_access`, evidence boxes, placeholders,
  receipts:** more mechanism than the requirements need. Each can be added later without changing the
  tree.
- **A classifier that approves:** it would run on whatever model OpenRouter serves.
