# Architecture

> Three files, three jobs: **this** one is the map and the cross-cutting facts, **`ADRS.md`** is the
> decisions and their reasons, and the **package doc comment** is the mechanism
> (`go doc ./internal/<pkg>`, `go doc ./agentkit[/<mod>]`) — the doc comments here are good, use them.

## What Nocturn is

A secure personal AI assistant in Go — a single binary, no foreign runtime, orchestrating an LLM
through permission-gated, human-approved tools.

The defensible angle: *mandatory out-of-band approval on a second device, WASM-isolated, in a single
Go binary without DB or cloud* (ADR-6).

Two threat classes, two defenses:

| Threat | Defense |
|---|---|
| malicious plugin/skill **code** | the WASM sandbox — isolates the code (ADR-1) |
| prompt injection abusing **legitimate** tools | the gate + out-of-band approval — isolates the effect (ADR-4) |

The ask is rendered from `gate.Action{Tool, Kind, Target}`, never from anything the model wrote, and
the runs it exists for are unattended. What decides is one permission tree per workspace (ADR-29).

## The two halves

**`agentkit/` — the engine.** Its own module; `go.mod` has no `require` block at all. An LLM-agnostic
turn loop, immutable tool/skill sets, sub-agents (a sub-agent is a tool), a one-way event stream,
per-turn and per-tree guards. Everything external is a port (`LLM`, `Tool`, `Logger`, `Store`). The
core is policy-blind. Sibling modules: `gate`, `runtime`, `tools`, `openai`, `gemini` (ADR-11).
Destined for its own repository — nothing nocturn-specific may leak in.

**`internal/` — nocturn.** The security boundary (sandbox, secrets, gated tools), what agentkit leaves
to its consumer (transcript persistence, skill sources, discovery), and composition per workspace.

```
cmd/nocturn        the binary: process spine, workspace open, `serve` daemon
internal/…         the packages below
agentkit/…         the engine + gate/runtime/openai/tools/gemini
mobile/            the companion app (Angular + Capacitor, iOS) — the second device
docs/              the documentation, plain Markdown by Diátaxis type; reference/tools.md is
                   generated; docs/public is the GitHub Pages site
catalog/extensions/<name>/  the published catalog's SOURCE — one folder per installable thing,
                   holding exactly what an install writes, plus entry.json and extension.sig.
                   Generated into docs/public/catalog.json (committed, CI-drift-checked)
sdk/_template/     the starting point for a plugin (manifest + JS + TS source)
media/             Remotion explainers — outside go.work, never linked (ADR-14)
```

## Request flow

```
   user turn (the terminal UI, or the mobile app over WebSocket)
        │
   cmd/nocturn ──> workspace.Open assembles the per-workspace stack
        │           (permission tree = cages + gate + answers · approver · persona · chat store)
   internal/chat ──> Manager starts/resumes an agentkit Session over the file-backed Store
        │
   agentkit.Session ──> turn loop: ask model → tool call | answer → tool → back
        │                tokens/reasoning stream on the ctx event sink
        ├─ agentkit/openai ── streaming SSE, native tool_calls
        │
   gate.Check(Action{Tool, Kind, Target}) ──> the tree: Decide(holder on ctx, tool's node, target)
        │    allow | ask | off; an "ask" asks a human, a chat's answer becomes a rule
        ├─ internal/hitl ── first answer wins across attached app connections,
        │                   or internal/push (APNs, FCM) wakes a paired device
        │
   secret.Injector ── credential injected host-side at the boundary (the guest never sees it)
        ▼
   the effect (HTTP/DNS/file/…) → egress scan / ingress redact → result back into the loop
```

## Package index

One line each — `go doc` the package for what it really does.

**agentkit (separate module)**

| Package | |
|---|---|
| `agentkit` | loop, ports, sets, sub-agents, events, guards, pausable budget; a tool's pictures ride beside its text result (`AttachImages`), and `ConversationImages` is what a tool may pick a picture from; a user message's `Context` (with its `ContextLabel`) is what the caller gives the model beside the person's words, shown to the model before them (`Shown`); a tool family's note for the system prompt (`PromptNoter`, `ToolSet.PromptNotes`) |
| `gate` | Policy→Ruling (with the ctx and the calling tool, `agentkit.CallingTool`), Grants with recall, Approver, `Check`, `Open`; `With` installs the name check as agentkit's `CallGuard`; what a tool declares beside its spec, in its own file: where its call carries its target (`WithTargets`) and that it only reads (`WithReadOnly`, `IsReadOnly`) |
| `runtime` | wires LLM+tools+skills+gate into ready-to-run sessions; `WithContext` puts what the policy reads on every session's ctx |
| `openai`, `gemini` | LLM adapters; go-openai exists only in `openai`; `openai.Transcriber` (input audio in a chat completion, plain HTTP) and `gemini.Transcriber` (REST `generateContent`) write a recording down; `openai.ImageClient` makes pictures (a chat completion with image output, or the Images API) |

**Security boundary**

| Package | |
|---|---|
| `sandbox` | wazero guest at zero authority + WASI + brokered imports + memory cap + wall-clock deadline |
| `secret` (+`/oauth`, `/bitwarden`, `/provider`) | store (a guest learns a secret exists, never its value), encrypted vault, host-owned injector, bidirectional leak scanner (`RedactResult` filters every tool result). `Source`: where secrets come from, `Search`/`List` answer metadata (`Item`: name, type, exact-host destinations, field names), `Resolve` a `Ref` (`<source>:<item>[/<field>]`) into typed `Material` (`Token`, `Login`, `SSHKey`) host-side; the vault is one (`NewVaultSource`), `SourceResolver` feeds any into the injector. `oauth`: the flows, token and `Record` storage over a `TokenStore`, and `ChooseClient` (flags, then a stored client, then the declared one). `bitwarden`: a pure-Go client (API-key login, PBKDF2/Argon2id, EncString 0/2/3/4, per-item keys, type 7 refused) exposing one organisation collection as a `Source`, change check by the account's revision date; tested against `vaultwarden/server:1.37.3` (`NOCTURN_VAULTWARDEN_URL`, CI job `vaultwarden`). `provider`: the registry of the kinds of store a source can be (one file each, a line in `registry`): its settings and credentials as `form` schemas, which a surface draws, and an opener to a `Mirror` (a `Source` kept unlocked and refreshed); Bitwarden the first. `Place` is the http consumer (an item into one header), `UseKind` the gate Kind of a secret's use; the injector asks a `Permit` before an owned binding rides; the scanner `Remember`s resolved values. Wired by `workspace` (`secretnodes.go`) |
| `auth` | device registry; bearers stored only as sha256 hashes, constant-time compared |
| `hitl` | out-of-band approval broker implementing `gate.Approver`; an `Approval` carries a `Detail` (the workspace's: holder, the device a spoken session asked from (`turnctx.Device`), secret, lock, length of a while), a summary of the call's arguments and its deadline, and `Waiting` lists the open ones; `Outcome` and `Record` are how an ask ended, as a workspace keeps it (`RecordOf`) |
| `inbox` | `Box`, a workspace's inbox: the items of the sources registered with it, named `<source>:<id>`, waiting ones on top, newest first, a read mark routed to the source that owns the read state (`Marker`), a `Viewer` for what a source shows whom; it knows no kind. `Log`, `inbox.json`: what a producer hands it (kind, title, message, its own data), newest first (200), with a read state; a record, never read to decide anything |
| `push` | APNs (iOS) and FCM (Android); a push is a WAKE, never a decision |
| `devicepush` | the adapter that reaches paired phones: `Notifier` (notify, and a work item popping or parked) and `Waker` (the approval broker's wake), routing each device to its platform's provider |
| `permtree` | The permission tree (ADR-29), the one source of what every holder may do: nodes (tools by source, secrets), holders on the ctx (`WithHolder`: `chat`, `chat:<id>`, `agent:<name>`, `remote:<device>`, `voice`, `ext:<name>`, `widget:<name>` and `widget:<plugin>/<template>`, `watch:<name>`), the profile's fields as nodes (`profile/<field>`), rules with cells off/ask/allow over a default layer from code (`FromSpec`). `Decide` (every target must pass, Allow not inherited), `Offered`/`Offers` (not off), `RuleFor` (an answer becomes a rule; never Allow for a non-chat holder or on a lock), `Encode`/`Decode` of `permissions.json`, `View`. Target types match through `netgate`, `pathgate`, `mail.AddressMatch` and `sshgate`. Wired by `workspace` (`policy.go`, `permissions.go`) |

**Tools & extensions**

| Package | |
|---|---|
| `tools` | the base tools: http_read/http_write/dns_resolve/ping (over `egress`), the confined file tools, time_now, notify, and `Compose` (code_run over one cage) |
| `work` | work items (ADR-32): typed content (a type of the registry `Types` — each built-in one a file, `type_<name>.go`, and a line in `Builtins`, asked for by its traits `Parked` and `Waits`, never by its name — its data checked against the type's schema and the blocks of its layout; the blocks a registry, `BlockKind` in `blocks.go`, each a file, `block_<name>.go`, and a line in `blockKinds`, as the app's `WORK_BLOCKS` in `features/work/blocks/`; `CheckLayout` checks a type's layout against it) plus an optional workflow (status, assignee, a draft's parked `Call`) and an optional `Reminder` (its time, its own part, `reminder.go`), in collections; one versioned file (`work.json`), a timer per item (pop, a parked call's expiry; `timers.go`), `AddTo` (a checklist's ticked entries into a collection, `block_checklist.go`), `MigrateReminders`; the item's content (`Content`, `content.go`: the fields a revision keeps, compared as JSON, `Changed` naming them, `FieldLabel` from the type's layout) kept as revisions whenever `Update` changes it (`revision.go`: `work-revisions/<id>.jsonl`, the last `RevisionCap` = 50, `Restore` appending the old content as the newest; their attachments held by `Refs`); the tools `work_create`/`work_update`/`work_list`, `work_history`/`work_restore` (`tool_history.go`), `collection_list`/`collection_create`, and `remind`/`remind_list` as aliases; `Parked` and `ParkedResult` (a parked call's result note) |
| `wake` | the self-continuation tool and its persisted timers; the workspace binds it to the chat managers |
| `script` | untrusted JS on QuickJS/wasm; exactly ONE host import, `nocturn.call`, plus WASI |
| `plugin` | sandboxed plugins; the manifest declares tools/`uses` cage/credentials and is reviewed WITHOUT running the artifact, and the extension points beside the tools (ADR-37, `extend.go`): `hosts` (the exact hosts its code reaches), `widgets` (templates, each with its `Definition`, `Manifest.Definitions`, ADR-40; a source must be a tool declared `readOnly`), `settings` (a form, folded into the config entries), `profile` (fields it reads). `ParseManifest` is the one parser, the catalog's build included; every call hands the code `{settings, profile}` (`Context`) |
| `mcp` (+`/authflow`) | stdlib-only protocol client over an injected transport + the gated connection layer (ADR-9), and `Auth`, the discover-mode OAuth sessions (Begin/Complete) the CLI and the app both drive |
| `widget` | widgets and watches (ADR-38): one engine (`Engine`) for a source (a tool with fixed arguments, `{{param.x}}` set by controls), a refresh and a mapping (`Mapping`, `Expr`: a bounded selector language with pure filters) of the answer to values; a widget renders a view with controls, a watch decides a condition and acts. Views, controls, refreshes, conditions and actions are registries (`Kinds`, `Builtin`), each kind a file; a spec names one as a one-key object (`Variant`). `Request` enumerates every call; nothing runs until it is accepted; a source must be a read-only tool (`Config.ReadOnly`); what a widget declares beside its calls (`Declared`: `places` chat/item/pinned, `runs` background/watched); a plugin template's `Definition` (ADR-40: its calls over every declared value, accepted once, `Covers` the widgets made from it, which then run under `widget:<plugin>/<template>`); backoff, idle pause, quotas (`Limits`); Home's arrangement (`layout.go`: `Pin`, `Home`, `Arrange`; each view kind's `Sizes`, `small`/`wide`/`tall`, declared with `Kinds.RegisterView`); `widgets.json` (the records, the accepted definitions and Home's pins); `Items` is the port onto work items; `Template` is a plugin's; the tools `widget_*`, `watch_*` (Kind `widget`, one file each, `toolDefs`) |
| `form` | the flat typed form schema of values a person fills in (a widget template's parameters, a plugin's settings): `Parse`, `Check`, `Typed`, `Sample` |
| `profile` | the household profile (ADR-39): places, language, units, time zone in `profile.json`; `profile_get`, `profile_set` (Kind `profile`, target the field); `Only` the fields an extension is handed; `PromptLine` |
| `imagegen` | `image_generate` and `image_edit` over the `Painter` port (the composition root adapts `openai.ImageClient`): gate Kind `image` with the model's provider id as the target, the owner's price as the ask's estimate (`hitl.WithCost`), the description egress-scanned, the pictures kept in the attachment store and attached to the call; registered only with an `imageModel` and an attachment store (ADR-34) |
| `ssh` (+`/sshtest`) | `ssh_exec` (ADR-35): one command on a server, its words single-quoted on the wire, logged in with an SSH key resolved host-side after the host proved its key. Two ports: `Keys` (where a key comes from; the workspace's secret nodes play it, `workspace/sshkeys.go`, over any `secret.Source`, Vaultwarden one of them, through `Logins` and `FromSource`) and `HostKeys` (trusted keys; `KnownHosts`, `ssh-hosts.json`, is one), a host's key asked about once over a connection that ends before any login (`ssh.hostkey`), a changed one refused; `Limits`. `sshtest`: an in-process SSH server that reads a command back into words |
| `mcpserver` | the server side of MCP over Streamable HTTP (initialize, ping, tools/list, tools/call; stateless), over a `Backend`; serve exposes a workspace through it at `/mcp` (ADR-25) |

**Context & composition**

| Package | |
|---|---|
| `memory` | the assistant's durable notes; catalog derived from the notes on disk and folded into every prompt, bodies on demand. Control plane, one writer |
| `netgate` | what a host means to the gate: `Kind` (`"net"`, the one Kind of every network reach), `Match` (`*.example.com` covers the domain and its subdomains) and `Suggest` (the parent domain), the host target type of the tree. http, dns, ping and MCP gate through it |
| `sshgate` | what a command on a host means to the gate: `Kind` (`"ssh"`), `HostKeyKind`, the target `<user>@<host> <command>`, `Parse` (a command into words with a shell's quoting; operators, expansions, globs, control characters and a backslash in a word refused, so the remote login shell must be POSIX sh-compatible), `Argv.Wire`, `Match` (the host as netgate, the command word by word) and `Suggest` (no widening of a command runner, `runners.go`), the tree's `ssh` target type |
| `pathgate` | what a path means to the gate: `Match` (a pattern covers a target, `*` not crossing `/`) and `Suggest` (the containing folder as the one wider pattern), the path target type of the tree. `file` and `memory` gate through it |
| `egress` | the one way an HTTP request leaves for a tool or a connection (`Guard.Do`): gate on the host, egress scan, credential injection, a secret named by alias (`Request.As`, decided by `Secrets`, pinned to its host across redirects), redirect checks, ingress redaction (whole body, or line by line when streaming). `http_read`, `http_write` and every MCP message use it; it refuses to exist without a scanner |
| `envvar` | `Bool`: the one parser of a boolean environment variable (1/0, true/false, yes/no, on/off; anything else an error naming it), read by `push` for `NOCTURN_APNS_PRODUCTION` |
| `fsutil` | `WriteFileAtomic`: temp file with a unique name, Sync, rename. Every JSON or vault file nocturn persists goes through it; memory notes do the same through `os.Root` |
| `turnctx` | the turn's identity on a `context.Context` (the chat id; the device a spoken session runs on): set by `chat` and `serve`, read by wake, notify, the work tools, `hitl`, the workspace's approver and the log handler, a leaf so none of them imports another |
| `frontmatter` | the shared `---` YAML preamble parser/renderer: skills and memory notes |
| `extension` | ONE tree, `extensions/<name>/`, and nothing else is installable — see below. Owns the credential key grammar (`Owner`, `SecretName`, `OwnerOf`) and `ShardTokens`, the `TokenStore` that keeps each extension's tokens in its own shard |
| `skill` | agentskills.io skills from the extensions tree → `agentkit.SkillSet`, with `{{config.x}}` substituted from the extension's config; unconfigured = still listed, body replaced by what to run |
| `discovery` | the shared name/skip rules for agents, skills, plugins, MCP (a skill names itself in SKILL.md) |
| `knowledge` (+`/embed`) | retrieval over `mnt/knowledge`: Markdown-aware chunking behind a `Reader` port, an `Embedder` port, hybrid cosine+BM25 fused by reciprocal rank, index outside the mount, one-minute reconcile (ADR-12) |
| `mail` | the household's mailbox over `go-imap/v2` — not an extension, one per workspace, own folder `mail/` (ADR-17) |
| `show` | the show tools (show_chart, show_table, show_diagram, show_html): validate a Vega-Lite spec, a table, Mermaid source or a page against `Limits` (`NOCTURN_SHOW_MAX_BYTES`, `NOCTURN_SHOW_MAX_ROWS`) and hand it to `agentkit.Show` with an id of its own (and the id of the block it `replaces`), the model told only that it was shown and the id; one prompt note for the family (ADR-33) |
| `chat` | file-backed transcript store + Manager (a message submitted while a turn runs is queued behind it, in order, and the chat is busy until it ran); what a call showed (`agentkit.Show`) kept on its node of the turn's tool forest; a chat's `Settings` (model preset, effort) in its meta, asked by every turn (`Configure`), stamped on an agent run (`SetOwner`); `OnDelete` reports a deleted chat's image refs; `Retry` runs the last turn again, failed or not (a regenerate), on the transcript before it, its owner message kept once and its answer and forest group dropped, only if it is still the turn `LastTurn` read, checked and dropped in one step (`ErrStale` otherwise; `LastTurn`, `OnRetry`; `serve`'s `chat.retry`, `chat.retried`) |
| `models` | the model presets from `models.json` (`NOCTURN_MODELS`; absent = one preset, `OPENAI_MODEL`): name, label, provider id, whether it takes images, audio and an effort; `Check`, `TakesAudio`, `ParseEffort`, and `Router`, the one `agentkit.LLM` that hands a turn to its preset's client (`agentkit.ModelFrom`) (ADR-30). One preset may be the `imageModel` (`Image`): no chat's, with its `imageApi` and `pricePerImage` (ADR-34) |
| `attachment` | the images, voice recordings and PDF documents sent into a workspace's chats and work items, and the pictures an image tool made: kept once by SHA-256 in `attachments/` through an `os.Root`, sniffed (JPEG/PNG/WebP, HEIC refused; WebM/Ogg with Opus, MP4/ADTS with AAC, WAV, a video track refused; PDF where `MaxFileBytes` is set), a ref used only as what it is (`Use`, `UseAudio`, `UseFile`, `Kind`), `Limits` (`NOCTURN_ATTACHMENT_MAX_BYTES`, `NOCTURN_AUDIO_MAX_BYTES`, `NOCTURN_FILE_MAX_BYTES`, `NOCTURN_ATTACHMENTS_PER_MESSAGE`); `Release` on a chat's delete, `Sweep` of what was never sent, both sparing what a chat, a work item or one of its revisions holds (ADR-30, ADR-31, ADR-32, ADR-34) |
| `agent` | declaration + cron only; `tools:` is a request (the tree holds what was accepted); `park:` whether its asks park as drafts (`Parks`: by default a scheduled agent's do); execution is injected by the workspace |
| `workspace` | the composition root, cut in two by what may not exist twice (ADR-15): `Open` builds the durable half, `Reload` swaps the derived `snapshot` behind an atomic pointer. It composes parts with an API of their own: `Permissions` (the permission tree: the gate's policy and the store of its answers in `permissions.json`, listed and revoked; `migrate.go` carries `grants.json`, the agents' `tools:` and `mcp-server.json` in once; `AcceptAgent`, `AgentAccess`), `Extensions` (the extensions tree: installed, listed, removed — a removal dropping its rules), the secret nodes (`secretnodes.go`, `secretconfig.go`, `secretpolicy.go`: the sources a provider opens (Bitwarden collections so far), several each by the owner's name with one alias namespace, the vault's entries and the extensions' credentials as `secret/…` nodes, synced by `StartAgents`, used by alias through `egress.Secrets`, listed by `secret_list`; `secretsources.go`: how each source fares — `SourceReport`, connected/locked/rejected/error with its reason scrubbed of the credentials, last sync, items, the items it skipped — and the daemon's add, remove and sync, the same steps as `nocturn secret source` applied to the running state) the work items in parts (`work.go` the store and an item popping, `work_tools.go` the tools' host side — the turn's link and attachments — `work_park.go` parking an agent's ask as a draft through `asked` and `AnswerWork` running a parked call under the live tree and resuming its run, `work_minichat.go` `SayWork`, an item's mini-chat, the item as its first message's context) and `Chats` (the two transcript stores, chats and agent runs, and their managers). `Registry` is the daemon's set of open workspaces; its `OnOpen` hangs the per-workspace wiring |
| `view` | what a surface shows of a workspace, computed once for the terminal and the app (ADR-26): chats and transcripts, agents (what each asks for and was not given, whether it runs, when it fires next, how it last went), an agent's request, the permission tree as the app edits it, the inbox's sources and their details (a waiting or ended approval, a device asking to join, a finished run, a notice, a work item waiting on the owner or popped; the app's `InboxEntry` is typed by kind), work items with their collections and types and an item's revisions (each laid out as the item, its changed fields old beside new as text), skills, plugins, MCP servers, the chat columns' rules, devices, joins, accounts, workspaces, the catalog, and the `Overview` (verdict, problems, each part's facts). Plain structs with the json tags the app reads, and the source of the app's TypeScript types (`tygo generate`, ADR-27); one mapping, domain → view. It reads through small roles of its own (`roles.go`) that the workspace, `chat.Manager` and `auth.Store` are asserted to play; the workspace does not import it |
| `serve` | WebSocket surface, tagged JSON, one file per domain; images and voice notes go over HTTP beside it (`POST /attachments/{ws}`, `GET /attachments/{ws}/{ref}`, device bearer in the Authorization header only — the app shows an image as a blob URL), and `chat.submit` names their refs. A voice note goes as its recording to a preset that hears audio; for any other it is transcribed through the `Transcriber` port (`WithTranscriber`; `agentkit/openai` and `agentkit/gemini` each have one, `NOCTURN_TRANSCRIBE` picks) when uploaded with `?transcribe=1`, and the transcript is its text (`voicenote.go`, ADR-31); `model.list` says per preset whether it hears audio and who writes notes down. A message is a serve struct — the envelope (`type`, `ws`), the commands and their replies — whose payload is `view`'s structs as they are; `shape_wire_test.go` pins the bytes, and the app's types are generated from these structs, `view`'s and the widget view models (`tygo.yaml`; a discriminant's literal is its `tstype` tag). `secretsource.*` (`secretsource.go`) lists, adds (or with `replace` replaces, by name), edits without credentials (`secretsource.update`: name, collection, organisation, sync; a new server refused), removes and syncs a workspace's secret sources for a device with `manage`; an add names its source and carries the account's four credentials, is refused on a connection that is not private (`transport.go`: TLS, a peer on this machine and a proxy there that says https, or a direct peer in a private address range that forwards nothing; resolved once at accept as `conn.private`, which the list reports), and no reply, broadcast, log line or error names them (`SourceCredentials.Redact`). `secret.*` (`secret.go`) lists the secrets a consumer can be given (`secret.list`), gives one by alias (`secret.bind`, `Workspace.BindCredential`) and makes a vault entry for a consumer's host (`secret.create`, private only); `plugin.configure`'s values and `mcp.add`'s OAuth client secret are private only too. It reaches a workspace through the narrow roles in `ports.go`, which `*workspace.Workspace` is asserted to play; `attach` composes each workspace's inbox from `view`'s sources over the daemon's broker and devices and the workspace's log and runs |
| `library` | the curated catalog extensions are installed from: daemon-wide, lazy, ONE configured host over TLS with every payload inline; `DefaultURL` is what an unset `NOCTURN_CATALOG_URL` means, `off` means no library |
| `webui` | the browser front-end, `go:embed`ded: the SAME Angular bundle `mobile/` ships, copied in by `generate.sh`, gitignored but for a `.gitkeep`. A file server and nothing else; absent bundle = a 503 page naming the build command |
| `tui` (+`/transcript`, `/logring`) | the terminal surface, `serve`'s sibling (ADR-13). It drives a workspace through the narrow interfaces in `workspace.go` (`Workspace`, `EventSource`), never the concrete type, and renders `view`'s structs: the workspace view lays out `view.Overview`, the sidebar `view.Chat`. `transcript` is the pure event→blocks fold, the Go port of mobile `chat-model.ts`, pinned by a convergence test |
| `speaker` | who spoke: Kaldi-compatible filterbank → embedding → cosine, `voices.json` per workspace. Chooses context and address, never permission. The threshold belongs to a CHANNEL: 0.50 close-talking, 0.45 satellite, measured — `internal/speaker/testdata/README.md` |
| `archtest` | tests only: the layering of this file and `conventions.md` held over every package of every module in go.work (`go list -json`, types checked from source against export data, standard library only); what breaks a rule today is listed beside it with its reason |
| `onnx` | the inference engine `speaker` runs on: a narrow ONNX subset in pure Go, no CGO |

### The workspace on disk

The folder IS the state — no DB, copyable and git-able as a whole (ADR-10). The model sees `mnt/` and
nothing else; the confinement is the mount scope, not a deny rule.

```
nocturn-data/
  devices.json         ← paired devices, process-wide (not per workspace)
  workspaces/main/     ← "main" is DefaultWorkspace; the FOLDER NAME is the identity (ADR-16)
    mnt/               ← the ONLY thing the LLM sees: file-tool root + sandbox /work (data plane)
    PERSONA.md         ← the assistant's system prompt (control plane, optional)
    agents/            ← child-agent declarations (host-read, not mounted)
    extensions/<name>/ ← everything installed, one folder each (below)
    mail/              ← mail.json + its own shard. Not an extension; a folder because a shard is
                         keyed by its PATH, so the passwords go when the mailbox goes
    permissions.json   ← the permission tree's stored rules, outside the mount, 0600 via a temp file
    ssh-hosts.json     ← the SSH host keys a person trusted, one per host (ssh_exec checks every host)
    vault.enc          ← encrypted credentials (this workspace's own key), outside the mount
    widgets.json       ← the widgets and watches: their descriptions and state, the templates accepted once, Home's order and sizes (outside the mount)
    profile.json       ← the household profile (outside the mount)
    work.json          ← work items and collections (tasks, questions, reminders, drafts, recipes …), versioned
    work-revisions/    ← each item's earlier versions of its content, <id>.jsonl, the last 50
    inbox.json         ← what the inbox keeps: ended approvals, notices; read state (outside the mount)
    chats/  agent-runs/ ← persisted transcripts (user chats · agent firings); images by ref only
    attachments/       ← the images and voice notes those chats carry, one file per SHA-256, outside the mount
    .trash/            ← a removed workspace is MOVED here; the registry's scan skips dot-dirs
```

**Never rename a workspace folder.** It is the input to the vault key and to every shard key — see
`.agents/docs/pitfalls.md`.

### `extension` — the one installable shape

`extensions/<name>/` carries whatever its files say: `SKILL.md` text · `plugin.json`+`plugin.js` code ·
`mcp.json` a remote server — and a folder may carry several (a household installs "Home Assistant",
not three things sharing a name). Beside the payloads: `manifest.json` (the declaration — typed
`config` a human supplies, `credentials` the host injects), `config.json` (what they typed),
`secrets.enc` (its own shard).

Owner is `ext:<name>`, credential key `ext:<name>@<host>/<cred>` — re-point it at another host and the
old token is not found. `CredentialDecl.Audience`: the zero value is the extension itself, `model`
additionally the model's own calls, which is what a SKILL needs.

## The tools that exist today

`internal/tools`, plus the heavy ones in their own packages.

| Tool | Gate |
|---|---|
| `http_read` `http_write` `dns_resolve` `ping` | `netgate.Kind`, target = host |
| `file_read` `file_list` `file_stat` `file_search` `file_write` `file_remove` `file_move` | `FileKind`, target = path, workspace-confined |
| `notify` | its node (`NotifyKind`'s spec gives the defaults) |
| `work_create` `work_update` `remind` (`internal/work`) | its node (`work.GateKind`'s spec: allow, attended or not) |
| `work_list` `remind_list` `collection_list` | ungated — an agent sees only what is assigned to it or made by it |
| `collection_create` | its node (`work.CollectionKind`: ask, attended or not; off for voice) |
| `work_history` | ungated — an item's revisions, for the items the caller sees |
| `work_restore` | its node (`work.RestoreKind`: ask, attended or not; off for voice) |
| `memory_write` (`internal/memory`) | `memory.Kind`, target = note path, outside `mnt`; allowed in chat, asked by an accepted agent |
| `memory_read` (`internal/memory`) | ungated — context, never authority |
| `ssh_exec` (`internal/ssh`) | `sshgate.Kind`, target = `<user>@<host> <command>`; the host's key `sshgate.HostKeyKind` on the first connection; its key `secret.UseKind` |
| `mail_send` (`internal/mail`) | `mail.SendKind`, target = recipient address, one check per address, asks in a chat and for an accepted agent; widening `*@domain`. Its attachments (workspace paths, kept refs) are read first: a path as `tools.ReadKind`, decided by `file_read`'s node (ADR-42) |
| `mail_attachment_save` | `tools.FileKind`, target = the workspace path it saves to; never overwrites |
| `mail_list` `mail_search` `mail_read` | ungated; reading PEEKS; `mail_read` lists attachments; registered only with a `mail.json` |
| `widget_create` `widget_update` `widget_delete` `watch_create` `watch_update` `watch_delete` (`internal/widget`) | its node (`widget.ToolKind`'s spec: ask); what a widget or a watch then calls is its own column (ADR-38), or its template's when an accepted one covers it (ADR-40); its source must declare that it only reads |
| `profile_set` (`internal/profile`) | `profile.Kind`, target = the field; asks |
| `profile_get` | decided by its name; allowed in a chat |
| `image_generate` `image_edit` (`internal/imagegen`) | `imagegen.Kind`, target = the image model's provider id; asks in a chat; registered only with an `imageModel` (ADR-34) |
| `time_now` `wake` | ungated — zero authority, `wake` bounded |
| `show_chart` `show_table` `show_diagram` `show_html` (`internal/show`) | decided by name: chat allow, agent on request, voice and remote off; a block into the transcript (ADR-33) |
| `whoami` (`internal/voice`) | ungated; registered only when `NOCTURN_SPEAKER_MODEL` is set |
| `knowledge_search` (`internal/knowledge`) | ungated; registered only when an embedding endpoint is configured |
| `code_run` (`internal/script`) | woven per cage by `tools.Compose` — a script's reach is its cage |
| `skill_read` (`internal/skill`), `skill_load` (agentkit) | context, never authority |

## Dependencies

agentkit core: **none**. nocturn: `wazero`, `coder/websocket`, `libp2p/zeroconf/v2`, `x/crypto`,
`x/net`, `x/oauth2`, `aho-corasick` (leak scanner only), `yaml.v3` (frontmatter only),
`lmittmann/tint`, `godotenv`, `grindlemire/go-tui` (pre-1.0, PINNED; only runtime dep is `x/sys`),
`emersion/go-imap/v2` + `go-message` (pre-1.0 beta, PINNED; they bring `go-sasl` and `x/text`),
`yuin/goldmark` (a mail's HTML part only, rendered from its Markdown; no dependencies of its own).
`go-openai` is indirect.

Rejected: langchaingo (290 deps, brings its own loop that bypasses our security).

Dev tools: `wat2wasm` (brew wabt) for the WAT test guests; `wasi-sdk` + a quickjs-ng checkout to
rebuild the interpreter wasm; `go-tui/cmd/tui` for the `.gsx` templates and `gzuidhof/tygo` for the
app's protocol types — deliberately NOT `go tool` directives, which would drag `x/tools`, `x/mod` and
`x/sync` into `go.mod` for generators that never ship.
