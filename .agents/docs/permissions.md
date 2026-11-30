# The permission model as it actually is

> Read this before touching anything security-shaped — it is easy to assume the stricter version.
> Rules and facts only. The reasons are ADR-29 (the tree), ADR-4, ADR-10, ADR-12, ADR-17, ADR-18,
> ADR-19, ADR-20, ADR-25, ADR-38 (widgets and watches), ADR-39 (the profile); the mechanism is in `go doc ./internal/permtree` and
> `internal/workspace/policy.go`.

## One tree

Every workspace has one permission tree (`internal/permtree`), and it is the only thing that decides.
Its nodes are the tools (`builtin/<tool>`, `plugin/<plugin>/<tool>`, `mcp/<server>/<tool>`, built per
discovery pass in `policy.go`'s `layerBuilder`) and the secrets (`secret/…`, a layer of their own
published whenever a source syncs, `secretpolicy.go`) and the household profile's fields
(`profile/<field>`, `profileNodes`); its columns are **holders**; a cell is
**off**, **ask** or **allow**.

- **Off means the tool does not exist for the holder.** What a holder is offered is `Offered` /
  `Offers` (`Permissions.cage`, read when a turn starts): the model is never shown an Off tool, and a
  call to one is refused anyway. `code_run` is composed over exactly the base tools offered.
- **Holders ride the ctx** (`permtree.WithHolder`), set by the surface, never by the model:

| surface | holder | set in |
|---|---|---|
| a chat turn | `chat:<id>`, which sees the `chat` column too | `workspace.inChat` (`runtime.WithContext`) |
| an agent run, and an agent called as a sub-agent | `agent:<name>` | `agentRuntime`, `subAgentTool` |
| a remote MCP call | `remote:<device id>` | `CallRemote` |
| a spoken session | `voice` | `Voice` (`voice.WithToolContext`) |
| a plugin's guest calling its `uses` tools | `ext:<plugin>`, on top of the holder it works for | `plugin.dispatchCall` (`permtree.WithExtension`) |
| a widget's refresh and its action keys | `widget:<name>`; `widget:<plugin>/<template>` for one made from an accepted template it lies within | `standingCaller` (`workspace/standing.go`), the holder chosen by the engine (`Engine.holderOf`) |
| a watch's refresh | `watch:<name>` | `standingCaller` |

  No holder on the ctx is a denial, logged at error level.
- **Every holder has a kind**, from one register (`permtree.holderKinds`, `Holder.Kind`): chat (and
  `chat:<id>`), voice, agent, remote, ext, widget, watch. The tree's wire sends it with each column
  (`view.PermissionHolder`); the app groups and names the columns by it (`core/holders/holder-kinds.ts`)
  and never reads it off the string. Three kinds are **caged** (ext, widget, watch): such a holder
  reaches only the places its own column names in the default or the stored layer, and the groups
  above them (`Tree.reaches`); every other cell of it is marked `Beyond` in the view. The app draws a
  dash there and offers no cell, and a node's page does not list it.
- **Inheritance passes only Off and Ask.** Allow holds only where it was set, so a tool a server adds
  starts at Ask. Allow on a tool with a target type covers **no** target; `*` is explicit.
- **Every target must pass.** A target is checked by the tool itself (`gate.Check` with the Kind and
  the host, path or address); its type and its matcher come from the Kind's spec (`kinds.Spec.Target`:
  `host` → `netgate.Match`, `path` → `pathgate.Match`, `address` → `mail.AddressMatch`, `ssh` →
  `sshgate.Match`, the host and the command's words in one target). No call site passes a matcher or
  a widening. A target pattern may hold spaces (an ssh command), never a control character.
- **A foreign tool's targets come from its mapping** (`extension.Target`: a type and JSON pointers
  into the arguments): a plugin's per tool in `plugin.json` (`target`), an MCP server's per tool name
  in the extension's `manifest.json` (`targets`, the publisher's) under the server's `mcp.json`
  (`targets`, the owner's, which wins). `Target.Check` reads every target host-side, before the guest
  runs or the call is sent, and checks each with the tool's own name as the Kind; the arguments sent
  on are the ones it read. A mapped argument that is missing (unless the tool's schema declares it
  optional), not a string or a list of strings, unreadable for its type, or a call with no target at
  all is refused (`extension.ErrNoTarget`), never let through without a target.
- **A tool without a mapping is decided whole** (Allow is a blank cheque). Discovery proposes a
  mapping from its input schema (`extension.Propose`), logs it and carries it in the inventory
  (`Inventory.Proposals`, `view.Plugin`/`view.MCPServer.proposals`); a proposal is never applied.

## How a check is decided (`Permissions.Decide`)

- The **name check** every `ToolSet.Call` meets decides a tool without a target type. For a tool with
  one, it only asks whether the holder has the tool at all; the tool's own check with its target
  decides.
- A mapped plugin or MCP tool's check with its own name as the Kind and a target is decided against
  the patterns under its node (`toolNode.kind` is the exposed name).
- An in-tool check of a Kind the tool's node is not decided by is refused (wiring, never a decision).
  Two Kinds are decided by another node, whichever tool checks them: `secret.UseKind` by the
  secret's node, and `tools.ReadKind` (`file.read`, a workspace file another tool reads to send on: a
  mail's attachment, `mailfiles.go`) by `file_read`'s node for the holder and an extension's column
  (`decideRead`); its Ask is never remembered, and a check without a path is refused.
  The one exception: an MCP tool's connection to its own server's host is covered by the tool's cell;
  any other host (a redirect) is refused.
- Under an extension's own code both columns must pass: the plugin's (Allow on what its manifest
  `uses`, every target, as a default; on the hosts it declares in `hosts` only, for a used tool whose
  target is a host) and the holder's. A plugin never widens a chat.
- A tool that is no node, a Kind nobody registered, or a check outside any tool call is refused.

## Defaults (the lowest layer, computed, never stored)

From `gateKindSpecs` and `builtinTools` (`policy.go`); a built-in tool missing from `builtinTools`
fails the discovery pass.

| node | chat | agent, remote | voice |
|---|---|---|---|
| `netgate.Kind` tools (http_read, http_write, dns_resolve, ping) | ask | off | http_read, dns_resolve, ping: ask; http_write off |
| `tools.FileKind` tools (file_write, file_remove, file_move, mail_attachment_save) | ask | off | off |
| `mail_send` (`mail.SendKind`) | ask (ADR-17) | off | off |
| `image_generate`, `image_edit` (`imagegen.Kind`, target the image model's id) | ask on `*` | off | off |
| `ssh_exec` (`sshgate.Kind`, target type `ssh`) | ask on `*` | off (no row) | off |
| `memory_write` (`memory.Kind`) | allow | off | off |
| notify, work_create, work_update, remind (their Kind's spec) | allow | off | allow (work_update off) |
| collection_create (`work.CollectionKind`) | ask | off | off |
| work_restore (`work.RestoreKind`) | ask | off | off |
| widget_create, widget_update, widget_delete, watch_create, watch_update, watch_delete (`widget.ToolKind`) | ask | off | off |
| profile_set (`profile.Kind`, target the field) | ask on `*` | off (no row) | off |
| profile_get | allow (decided by its name) | off | off |
| `profile/<field>` | — | — | — (no default but one: Off in `ext:<name>` for a field its manifest declares, `pluginProfile`, which marks the field as in its reach; every other holder has nothing) |
| a tool decided by its name (file_read, time_now, code_run, a sub-agent, a plugin's tool …) | allow | off | the old voice cage's read tools: allow; the rest off |
| a plugin's tool with a target mapping | allow on `*` | off (no row) | off (no row) |
| an MCP server's tool | ask; allow where the server sets `readOnlyHint` | off | off |
| an MCP server's tool with a target mapping | the same cell, on `*` | off (no row) | off (no row) |

`readOnlyHint` is the server's claim: it picks the chat's default (`mcpTool`), and it is what makes the
tool a possible widget or watch source (below); it allows nothing else anywhere.

The chat's cell at an extension's tool is `workspace.ChatDefault` (plugin Allow; MCP Ask, Allow where
read-only), which both the default layer and the catalog listing use: `view.Entry` gives each tool
of an entry its `chat` cell and a server entry its `serverChat`, so the install review in the app
shows what installing gives and says no word of its own.

**Agents and remote devices have nothing by default.** An agent's `tools:` is a **request**:
`nocturn agent accept <name>` writes the owner's rules for it (per requested tool the Kind's
unattended rule: ask where an unwatched run asked, allow where it ran free), `nocturn agent show
<name>` sets the request beside the column. A request beyond what is accepted is logged and notified
(`notePending`). `autonomy:` is no longer read (a diagnostic says so): an agent's Ask cells ask the
workspace's approver out of band, and one without any never asks anybody. A remote device gets
exactly the rules set for `remote:<device id>`: `nocturn remote allow <device> <tool>...` writes them
(the Kind's unattended rule per built-in tool, ask for any other).

**Widgets and watches have nothing by default** (`workspace/standing.go`). A source must be a tool that
declares it only reads (`toolNode.readOnly`: a built-in's `gate.WithReadOnly`, set in the tool's own
file; a plugin tool's `readOnly`; an MCP tool's `readOnlyHint`): the engine refuses any other at put
and before every refresh (`Engine.readsOnly`); an action key may call any tool. Their request is every
call they can make, enumerated by the engine (`widget.Request`: the source with every value a control
may set, each action key's call). Accepting it (`widget.accept`, manage; `AcceptStanding`) replaces the
holder's column: Allow on each exact target a refresh reaches (read with the tool's own mapping, a
built-in's from `builtinTargets`), Allow on the node of a tool decided whole, Ask on the node of a tool
an action key calls; or the owner's cell per tool. A call to a plugin's tool also asks for that
plugin's reach: for a plugin declaring `hosts`, a row per used base tool whose target is a host, the
hosts its targets and the plugin's tool its `via` (`pluginReach`), Allow per host when a refresh calls
it, Ask on the node when only an action key does; a plugin without `hosts` has no reach a request can
name, so its code reaches nothing for a widget. A request whose targets cannot be read is refused.
The engine runs nothing until the request as it is now is accepted (its hash; a new place a picker
offers changes it). A refresh is called with no approver, so an Ask is refused (`denied`); an action
key's call has the workspace's approver. `widget_update`, `widget.set` and a removal drop the column
(`onStanding`). No answer ever sets a cell for a widget or a watch (`Rule.Validate`).

**A plugin's template is accepted once** (ADR-40, `workspace/definitions.go`). Its definition
(`widget.Definition`, computed from `plugin.json` alone by `Manifest.Definitions`) is every call any
widget made from it can make, each parameter over its declared values (a control's options, an
`enum`, "any of the household's places", or free where it reaches no target), its shortest interval,
`runs`, `places`, and the plugin's hosts and `uses`; its hash is what is accepted. The install review
shows it (`view.LibraryEntry.templates`) and `library.install` accepts the ids it names by the hash
shown; the extension page accepts one later (`widget.acceptTemplate`) or takes it back
(`widget.revokeTemplate`). Accepting (`AcceptDefinition`) replaces the column
`widget:<plugin>/<template>` with the rules of its calls at the household's places now, written as for
a widget; when the places change the column follows, a rule per new place added and one per removed
place dropped, nothing else touched (`followPlaces`). A widget made from the template runs under that
column with no acceptance of its own while the definition is accepted as it is now and covers it
(`Definition.Covers`: every call it can make among the definition's at its own free values, no shorter
interval, its places and runs within); otherwise it is a widget like any other, under `widget:<name>`.
Every reload drops the acceptance and the column of a template that is gone or whose request changed
(`syncDefinitions`), so an update that changes it waits for the owner. A widget accepted on its own
before templates were accepted once keeps its column and its acceptance (`widgets.json` gains
`definitions` only when one is accepted).

**An extension's code reads the profile only where granted.** A plugin declares the fields it reads
(`plugin.json` `profile`); on every call it is handed those whose node is Allow in `ext:<name>`
(`grantedProfile`). The owner grants with `profile.grant` (manage), a rule like any other.

## Answers (`Permissions.Remember`, `permtree.RuleFor`)

- **once** stores nothing; **for a while** (`gate.RecallSession`) a timed Allow in the asking chat's
  own column (`chat:<id>`, for `forAWhile` in `workspace.json`, default 2 h); **always** an Allow in
  the `chat` column on the asked target or a widening its type offers (`*.example.com`, `notes/*`,
  `*@domain`, never `*`).
- Only a chat's answers are remembered: for agents, remote devices, voice, extensions, widgets and watches the ceiling
  is `RecallNever`, so they are asked every time. A locked place refuses an answer's Allow (ceiling
  never). An answer cannot lift Off.
- **A terminal approval has no timeout**, unlike `hitl`'s two minutes; `gate.Check` pauses the turn's
  clock around the ask. The option set is minted from `gate.Answers` for the action, the ceiling and
  the policy's widenings, and the approval request names the asking tool.
- **What the app is told of an ask** (`hitl.Detail`, put on the ctx by the workspace's approver,
  `workspace/asking.go`): the holder the call is for, the secret's alias, whether the place is locked
  (`Tree.Locked`), how long "for a while" lasts, and a summary of the call's arguments
  (`hitl.Summarize`, from `agentkit.CallArgs`: the model's words, cut to one line of `key=value` and
  shown as data). The wire calls the gate's `session` recall `timed`, with its `durationMs`. The same
  approver keeps how each ask ended (`hitl.Record`) in the workspace's inbox log, read when a person
  answered it; the inbox shows it beside the asks that still wait (`view.EndedApprovals`,
  `view.WaitingApprovals`).

## Parked asks (`workspace/work.go`, ADR-32)

- **Who parks:** an agent's own run (`permtree.Agent`, the turn's chat a run of that agent; a
  sub-agent in a chat waits as before) whose declaration parks (`agent.Agent.Parks`: `park:`, by
  default on for a `when:` agent). Chats, voice and remote devices never park.
- **Parking is the approver's, not the tree's:** `asked.Ask` keeps the call as a `draft` work item
  (tool, the model's arguments, the gate's Kind and target, holder, run, the tool's schema, and its
  `Asks`: the (Kind, target) pairs it shows the owner — the ask that parked it and every target its
  arguments reach, read as the gate reads them, `callAsks` over `toolNode.targetMapping`) and
  returns `work.Parked`; the broker is never asked and no `hitl.Record` is kept. The result filter
  (`work.ParkedResult`) gives the model a note instead of an error. The tree decided Ask; parking only
  moves when the owner answers.
- **An approved draft runs under the live tree** (`AnswerWork`, `runParked`): as its holder, in its
  run, the tool looked up in the holder's cage of now (gone = refused). An Ask of *that tool's* call
  whose Kind and target are among the draft's `Asks` is answered by the owner's approval
  (`withOwnerAnswer`, `ownerAnswered`; nothing is remembered, a lock changes nothing); for edited
  arguments the `Asks` are the targets those reach, nothing of the drafted ones. Off and an edited
  target under Off refuse. Any other ask (a redirect to another host, the key a secret's use names,
  another tool's inside a script) is not covered: it parks the call again as a new draft, which
  carries the questions already answered beside the new one and replaces the old (`Replaces`), or,
  for a holder that does not park, asks as it would. A confirmation (`kinds.Spec.Confirms`, a host's
  key) is never a draft's to answer: while an approved draft runs it is asked live and never parked
  again (`Permissions.confirmation`).
- **A draft's time:** past `Call.Expires` it is dropped and its run told (`Store.OnExpire`,
  `draftExpired`), by its timer or by `Claim`, which refuses a late answer (`work.ErrExpired`). A
  draft left in progress by a process that ended mid-answer is dropped on open (`Store.Recover`,
  `work.Interrupted`), never answered twice; its run is told (`draftInterrupted`).
- **The model never answers or edits a draft:** `work_update` refuses one, `work.create` refuses the
  type; only `work.answer` (and `work.say` on a waiting draft, which is a send-back) answers, and only
  from a device that may approve (`capabilities.approve`; `errMayNotAnswer` in `serve/work.go`): all
  four answers, since each ends the ask, as the broker is handed to no other device.

## Stored rules: `permissions.json`

Per workspace, beside the vault, outside the mount, 0600, written atomically (`fsutil`), versioned
(`permtree.Encode`/`Decode`). Every change reads the file again first, so the terminal and the daemon
do not overwrite each other; a reload reads it again. **A file that cannot be read fails closed**:
nothing is allowed or offered, every decision logs why at error level, nothing is written over it.

**The owner edits it from the terminal** (`cmd/nocturn/perms.go`, `internal/workspace/permedit.go`):
`nocturn perms show [--holder H] [--node N]`, `perms set <holder> <node> [target] allow|ask|off [--lock]`,
`perms clear`, `nocturn remote allow <device> <tool>...` and `remote show`. They work on the folder, as
`agent accept` does: read the file again, `permtree` validates (`Encode` refuses what `Rule.Validate`
refuses), write atomically, source `owner`. A workspace without a `permissions.json` is refused (its
first open migrates). Holders are resolved before they are written: `agent:<name>` must be declared,
`remote:<id or name>` is resolved by the device registry (`devices.json`) to the id the tree is keyed
by, `chat:<id>` is refused. A node must exist: a built-in tool, a group of one, or under an
extension whose folder is there. Offline (no daemon) the tree holds only the built-in tools and the
agents' sub-agent tools; a rule on a plugin's or MCP server's tool is shown as *stored*
(`View.Unplaced`) and only a running workspace places it (`Workspace.PermissionView`, shown in the
terminal UI's workspace view, section 8 `permissions`, read-only). `view.PermissionColumns` is the one
rendering of a tree view (rows, cell, where it comes from) for both.
**A running daemon picks an edit up at its next reload** (`nocturn reload`, or `--reload` on the
editing command, which calls it): the same mechanism as `agent accept`. There is no watcher and the
daemon does not re-read `permissions.json` on its own; `Decide` reads a published tree, and only
`Permissions.change` and `setLayer` (a reload) refresh it from the file. Re-reading in `Decide` would
need an mtime check on the hot path in `policy.go`; not done.

**The owner edits it from the app** over the same tree the daemon decides by (`permission.*`, all of
them `manage`; `serve/permission.go`): `permission.tree` (`view.PermissionTree`: per holder and per
node the cell, its origin `set`/`timed`/`inherited`/`default`/`none`, who set it, the lock, the
chats' timed ticks; a column for each paired agent device, from `Host.RemoteDevices`),
`permission.set` (`Permissions.SetRule`) and `permission.clear` (`Permissions.ClearRule`: removes a
pattern from a column, lifts a lock) under the terminal's rules, which are one function each
(`ownerSet`, `ownerClear` in `workspace/permissions_edit.go`: the holder, `Rule.Validate`, a place in
the tree; only which tree places the rule differs, the live one placing plugin and MCP tools; a
pattern is added by setting a cell at it), and `permission.end`
(ends one chat's timed grant). A change is broadcast as `permission.changed` and decides at once:
`Permissions.apply` builds the tree over the new rules before writing, so a refused edit stores
nothing. An agent's request is `agent.request` (`view.AgentRequest`: requested, proposed, held,
pending) and `agent.accept`, which takes the owner's own cell for any requested tool.

The app's grant list (`grant.list`, `grant.forget`) shows and drops the chat columns' rules
(`view.Grant`: node, target, chat, cell, until, source). Removing an extension drops the rules on its
nodes, its own column, and a chat's remembered network answer for each host its credentials went to
(`Permissions.forgetExtension`).

**Migration, on the first open with the tree** (`migrate.go`, idempotent, logged, the old file kept as
`<name>.migrated` until the next release): `grants.json` → Allow in `chat` on each built-in tool of
the grant's Kind for its target (grants on a tool's name alone, a remote agent's first use, are
dropped); each agent's `tools:` → its column (the Kind's unattended rule; Ask cells Off for an agent
that was `strict`); `mcp-server.json` → Ask for every paired device of class `agent`, only in a
process that knows its devices (the daemon). Nothing else reaches an agent or a remote device.

## The system prompt is live, the identity is not

`resolvePersona` is evaluated ONCE at `Open`. The memory index is folded in per turn via
`agentkit.WithSystemFunc` (`composePrompt`). The block is omitted when memory is empty or the holder's
cage holds no memory tool — a narrowed agent must not be handed the user's notes. Before it come the
notes of the tools the cage offers (`agentkit.PromptNoter`, each family's once, at most 2 KB; the show
tools' says visual output goes only through them), so a family that is off says nothing. Agent runs
and sub-agents get the same treatment.

## Secrets (`secretnodes.go`, `secretconfig.go`, `secretpolicy.go`)

- Three kinds of secret node, none made by the model: `secret/<alias>` per item of a mirrored source's
  collection (Bitwarden; several sources, each by the owner's name, share the namespace; alias
  slugged from the name, kept by source and item id in `secret-aliases.json`; a name another source's
  item holds gets `-<source>`, one of the same source `-2` (`aliasFor`); `vault` and `ext` are never
  an item's alias), `secret/vault/<name>` per entry
  of the workspace vault (`nocturn secret set vault/<name> --host …`; destinations in `secrets.json`),
  `secret/ext/<extension>/<credential>` per credential an extension declares with a header or a query
  parameter.
- **Destinations are exact hosts** (port included when the URI names one); an item's http(s) URIs
  only. A node without one is shown, logged and not offered. A call to any other host is Off.
- **Defaults:** a mirrored item and a vault entry ask in `chat`, off for agents, remote devices and
  voice; an extension's credential is off for everyone. Its extension's own column gets a stored
  Allow, source "installed with <ext>", when discovery first sees it without a rule for that column
  (`grantInstalled`); the owner takes it back by setting Off, which is never written over.
- **SSH keys** (ADR-35): a mirrored SSH key item's destinations are its Text field `host`
  (`admin@fw.example`, several at once; Bitwarden gives an SSH key no URIs), a vault entry's are
  `--host` with `--ssh-user`; each names the login there. Such a node rides no request (`Use`
  refuses it) and is used by `ssh_exec` alone through the `ssh.Keys` adapter (`sshkeys.go`):
  `secretNodes.Login` picks the login (`ssh.Logins.Pick`) and refuses a key the caller is not offered,
  `secretNodes.Key` checks `secret.UseKind` with `<alias>@<host>` and hands back how to resolve the
  key, which the tool does only after the host proved its trusted key.
- **SSH host keys** are no rules: `ssh.hostkey` is a confirmation `sshgate.Spec` declares
  (`kinds.Spec.Confirms`, decided by `Permissions.confirm` for any Kind that declares one): it
  asks whoever holds `ssh_exec`, every time a host is new, with `RecallNever`; an approved key goes
  into `ssh-hosts.json`, and a
  changed one is refused until the owner removes the old (`ForgetSSHHost`, `sshhost.forget`,
  `nocturn ssh forget`).
- **Use by alias:** `http_read`/`http_write` `as`, through `egress.Request.As`. `secretNodes.Use`
  checks the request's URL against the destinations (scheme too, where the URI named one), then
  `gate.Check` of `secret.UseKind` with Target `<alias>@<host>`, which `Permissions.Decide` hands to
  `decideSecret` (the holder's column, and under an extension's code its column too). An answer is
  remembered on the secret's node (`rememberSecret`): for a while in the chat's own column, always in
  `chat`. Only then is the material resolved (`secret.Place`) and put into one header; the scanner
  `Remember`s the value; a redirect to another host is refused.
- **A connection's secret** (an MCP server's `secret:`) is decided only in the server's own column,
  Allow or refused, never asked. `Extensions.AddMCPServer` (`mcp.add` with `secret`) and
  `Workspace.BindCredential` (`secret.bind`, `mcp.SetSecret`, the former alias's Allow taken back,
  a token in its shard removed) write that Allow; a hand-written or catalog `mcp.json` gets nothing.
  Both refuse a secret whose destinations do not include the server's host (`secretNodes.chooseFor`),
  an SSH key and an extension's query credential. `MCPStatus.NeedsCredential` says a choice would
  let a server connect (`connectionReady`, or a token server whose token is missing).
- **Giving a secret** (`credentials.go`): `Workspace.SecretChoices` lists every node a consumer can
  be given, by alias, type, where the value is kept (vault, a source, an extension's own shard, which
  is the vault partitioned by owner) and destinations, never a value (`secret.list`, manage).
  `Workspace.BindCredential(consumer, alias)` gives it (`secret.bind`, manage, any connection): an MCP
  server by alias (above), an extension's credential by a reference to the node's `From`
  (`SetCredential` with a ref). Refused: an alias that is not there or cannot be used, a host not
  among its destinations, the consumer's own extension's credential, the mailbox, an OAuth
  credential. `Workspace.CreateVaultSecret` makes `vault/<name>` for the consumer's hosts
  (`secret.create`, private connection only, never over an existing name).
- **An extension's credential rides only on its column's Allow:** the injector asks `permit` before an
  owned binding is stamped; a refusal aborts the request. So does a credential without a value: a
  declared credential never lets its request go out without it (`secret.CredentialError`, naming the
  secret; `ErrNotFound` when nothing is stored). For an MCP server's own OAuth credential that is
  "nobody signed in" (or a refresh answered `invalid_grant`), and the connection reports
  `mcp.AuthRequiredError`, the `needs auth` state (`Conn.signInNeeded`); sign-in's discovery probes
  the server itself and needs no 401 from it. A credential may point at a source item
  instead of a value (`<key>.ref` in its shard, `nocturn secret set … --ref`): its resolver resolves
  from the source at use and the scanner learns the value, and refuses when the reference names a
  node whose destinations do not include the credential's host (`refResolver`, `secretSet.byFrom`).
- **Sync:** `StartAgents` runs the sources (`run`): unlocked at start from the vault's
  `source:<name>/…` entries, re-synced every `sync` (default 5 min, at least 30 s), a `Refresh` that
  finds the revision date unchanged lists nothing. A failure is logged and the source shows locked;
  a source that was never listed keeps its aliases and rules. An item a successful listing lacks
  (and the source did not skip as unreadable) loses every rule on its node and then its alias; while
  the rules cannot be dropped the alias stays taken, so no rule reaches another item.
- **Sources** (`secretconfig.go`, `secretsources.go`): `AddSecretSource` with `AddSource` refuses a
  taken name, with `ReplaceSource` a name nothing has (new settings and credentials, aliases and
  rules kept). `UpdateSecretSource` (`secretedit.go`) edits one without credentials: a rename moves
  its credentials, aliases and the extensions' `--ref`s to its items (aliases and credentials copied
  before `secrets.json` names it, the old ones dropped after), a new URL is refused. `RemoveSecretSource`
  drops the source's rules before its aliases, and touches no other source's. A source named `bitwarden` is one configured before names; it needs nothing migrated.
- **What the model sees:** `secret_list` (chat allow, others off by default): alias, type
  (`ssh-key` among them), the source's name for a mirrored item and destinations of the holder's
  offered secret nodes. Never a value, a
  username or a note.
- Removing an extension drops the rules under `secret/ext/<ext>` too (`forgetExtension`).

## Credentials

- A credential belongs to what declared it and dies with it (ADR-20). `extension.Decl` is the one
  shape, `bindExtensions` the one registration, the shard beside the folder the one storage. There is
  no workspace-wide `bindings.json` and no `NOCTURN_SECRET_*`.
- Seeding: `nocturn secret set <extension>[/<credential>]` — one grammar, no kind in it
  (`workspace.ResolveCredential`); the credential may be left out when the extension declares exactly
  one. The mailbox answers to the same grammar (`mail/imap`, `mail/smtp`) though nothing installs it.
  `workspace.SetCredential` (value or reference) and `RemoveCredential` are the one writer of a
  credential: the CLI, `plugin.configure`, `secret.bind` and `SetupMail` (`mailbox.go`, which `nocturn
  mail setup`/`check` call) all go through them.
- Revoking: `nocturn secret rm`. Values a human types: `nocturn config <extension> k=v`, typed and
  validated on the way in AND on the way out, because they are substituted into text the model reads
  every turn.
- From a device, for a plugin: `plugin.settings` (any device) reads its form, its stored values and
  whether each credential has a value; `plugin.configure` (manage; `Workspace.ConfigurePlugin`) writes
  the same two stores — the values validated against the form and the config entries, the credentials
  into the shard (a locked vault refuses them, an OAuth token is not typed in) — the whole change
  validated before anything is written, then reloads. A credential's value never travels back to a device and is in no log line or error.
- A value from a device crosses the network only over a private connection (`privateTransport`:
  TLS, this machine, or a direct peer in a private address range that forwards nothing — the home
  network, where it travels unencrypted, as the owner accepts): `secretsource.add` (the credentials its
  provider declares), `secret.create` (an SSH key's too), `mail.setup`'s password,
  `plugin.configure`'s `secrets` and `mcp.add`'s OAuth `client_secret` are refused otherwise, before
  the payload is read. An OAuth client secret from `mcp.add` is kept in the server's shard as its
  `oauth.Record`, never in `mcp.json`; `oauth.ChooseClient` prefers it at sign-in and refresh.
- Removing an extension drops its rules and a chat's remembered network answer for its credential's
  host — skills, plugins and MCP servers alike (`Permissions.forgetExtension`).
- The resolution store is REBUILT from disk on every discovery pass, so `secret rm` reaches the
  running daemon. The injector is written at the END of a pass, after everything that can fail, and is
  cleared by asking the injector what it holds, not the last published snapshot.
- Secrets never enter the guest: presence only, value injected host-side at the boundary. Egress
  carrying a secret is blocked, ingress is redacted.
- A credential rides in a header (`header`, `prefix`) or a URL query parameter (`query`), one of the
  two (`secret.applyTo`). A query credential is `Set` on the URL `egress.Guard.Do` then sends, over
  whatever value the caller put there (a guest's public demo key); the egress scan runs over the
  caller's URL, an HTTP client error names the caller's URL, a redirect does not carry it (a
  Location names its own query), and it rides only its extension's own requests (`as` refuses it).
- Mail passwords never ride the HTTP `secret.Injector` — they are used at the IMAP/SMTP boundary by
  the host (ADR-17). They are **two vault entries, not one JSON blob**, so `scanExact` knows each
  value separately; a blob would register as a single secret and let the bare password through. The
  **username stays out of the vault**: it is the household's own address and a registered secret
  would be redacted everywhere it legitimately appears.
- An outgoing mail body runs through `ScanEgress` — model output to a third party is the shortest
  exfiltration path there is — and the refusal handed back to the model is generic, because the
  specific error would tell it which text is a stored secret. Incoming mail is `RedactIngress`.

## Skills, plugins, the catalog

- A skill may declare a credential, which is where ADR-10's "a skill carries zero authority" has its
  boundary: the binding is `Ambient` (a skill has no runtime, so it rides the model's own
  `http_read`). `library.validSkills` REFUSES a credential-bearing skill from a remote catalog and
  accepts one from a file or loopback — the same `signaturePolicy` split plugins use. `go generate
  ./catalog/` declines to publish one and says so.
- **Text needs TLS, code needs a key** (ADR-19). A catalog plugin entry carries manifest and
  `plugin.js` inline and is refused unless an Ed25519 signature over
  `id·folder·sha256(manifest)·sha256(script)·sha256(skill)·sha256(listing)·serial` verifies against a
  key in `library.signingKeys`. `internal/library/freshness.go` remembers the highest serial accepted
  per plugin (`catalog-serials.json`) and refuses to go back.
- What signing does NOT cover is what the manifest asks for: `uses` (the guest's cage — a toolset
  subset, no static host list), `credentials` (binds a token to a host), `oauth` (names the account).
  That triple is the review surface a client must show; `catalogFrame` pulls it out of the signed
  manifest and `plugin.list` says which are already installed.
- A catalog may be a FILE: `NOCTURN_CATALOG_URL=./my-catalog.json` or `file://…`. The signature rule
  is tied to the SOURCE (`Store.signaturePolicy`): remote requires one, a file or loopback does not. A
  signature that IS present must verify either way.
- The catalog fetch is host egress, like the LLM and embedding endpoints and APNs — no model output
  flows into it, so it passes no gate. Lazy, never at startup.
- `library.install` names an entry, it never carries one. `internal/serve/invariant_test.go` walks the
  declared type so the rule survives a convenience field added later. Sideloading stays a file copy on
  the host.
- A plugin may bundle a SKILL.md, folded in by `foldPluginSkills`. A hand-written skill of the same
  name WINS.
- A plugin's tools are exposed before its account is connected, and the failure names the fix
  (`Plugin.explain`).
- A catalog plugin ships NO OAuth client id. The manifest carries the endpoints; the person supplies
  the client once with `nocturn auth <plugin> --client-id …`, stored beside the token in the plugin's
  shard (`pluginRecord` prefers it). The ENDPOINTS still come from the signed manifest.
- Removing an MCP server drops the rules on its tools and the remembered answer for its host.

## Devices and the wire (ADR-18)

- `manage` is a **capability, not a gated action**. Held by `ClassApp`, `ClassWeb` and `ClassTool`,
  never by `ClassAppliance`.
- Device classes are interpreted in ONE function, `serve.capabilitiesOf`, with `serve.classFor`
  deriving which class a holder gets from the platform it already sends. `internal/auth` stores a
  class and never compares one. The class is **never on the wire**. `capabilities` is unexported and
  `internal/serve/invariant_test.go` walks the tree for class constants outside three allowlisted
  files.
- A domain of commands has a floor (`domains` in `internal/serve/conn.go`, checked by `dispatch`
  with `covers`): everything a surface uses takes `chat`, `voice` takes `speak`, `capture` takes
  `captureAudio`, `join`/`device` take `enrol`. `ClassAppliance` holds `speak` alone. What a
  connection is SENT is a class question too, answered in one place, `capabilities.receives(stream)`:
  household broadcasts and a spoken session's words need `chat`, its state and interrupt need `speak`.
- `ClassWeb` = approve + enrol, **not** captureAudio — what keeps it from being a second spelling of
  `ClassApp`, and what makes `covers()` refuse to let a browser mint a `ClassTool`.
- `bootstrap` (arm a pairing code) belongs to `ClassTool` alone: its bearer is a 0600 file beside the
  vault.
- Every credential with a TTL has a way to get another one: `nocturn pair` (→ `POST /pair/code`) any
  time, `auth.BootstrapMaxTries = 5`, and `daemon.json` carries **two** bits — `paired` and
  `bootstrap`. `householdCanEnrol` is the single predicate both `serveOn` and `handleDaemon` ask.
- Devices are revocable: `device.list` / `device.forget`, gated on `enrol`, `auth.Store.Forget`.
- Only our own pages may talk to the daemon from a browser (`internal/serve/origin.go`, applied in
  `cors`, which wraps the whole mux and therefore the `/ws` upgrade). Allowed: no `Origin` at all,
  same-origin against `r.Host`, Capacitor's webview origins (read out of the pinned source), and
  `NOCTURN_DEV_ORIGINS`.
- **`hostOK` runs BEFORE `originOK`, and that order is load-bearing.** The Host must be
  un-rebindable: an IP literal, `localhost`, or `.local`. A real hostname is named once via
  `NOCTURN_HOSTNAMES`.
- A browser is not a second device for the unattended case: no push provider carries one, so
  `ClassWeb` answers only while its tab is open.

## Zero ambient authority

The wazero guest gets nothing; every capability is an explicitly handed host window — unforgeable by
absence.
