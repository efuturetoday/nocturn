# nocturn's model: the red thread

Status: agreed with the owner (ADR-41). Written after he noticed that features were each built
cleanly but without one line through them (credentials could be set in six different ways). Every
feature, new or old, is checked against this page; a deviation is a bug in the feature or a change
to this page, never a quiet exception.

## The nouns
Everything nocturn is made of is one of these. A feature that needs a new noun is a change here.

| noun | what it is | its one home in the app | its one store |
|---|---|---|---|
| **Workspace** | a household's world: everything below lives in one | the drawer's workspace box | `workspaces/<name>/` |
| **Holder** | whoever acts: you in a chat, voice, an agent, a device, a widget or watch definition, an extension's own code (later an outpost) | Permissions (a column); the ones that run on their own also in Automations | the tree's columns |
| **Place** | whatever can be reached: a tool and its targets, a secret, a profile field | Permissions (a row) | the tree's nodes |
| **Grant** | holder × place → allow / ask / off, for once, a while or always | the cell; an answer to a question writes one | `permissions.json` |
| **Secret** | a value nobody shows the model: a token, a password, a key | **one** Secrets page: every secret, where its value lives, who may use it | nocturn's vault, partitioned by owner (the workspace's own entries, and each extension's and the mailbox's shard, which goes with its folder), or a source (Vaultwarden) — never a copy elsewhere |
| **Extension** | a kind of thing nocturn can do or talk to, built in (SSH, Mail, Vaultwarden) or installed (a plugin, a skill, an MCP server): a manifest declaring tools, targets, the secrets and settings it needs, profile fields, widget templates, a skill. Under it, zero or more **connections**: its configured instances — an account, a server, a host, a mailbox, a source (`vault-home`) — added, watched and edited on the extension's page. "Connection" is never a section of its own | Extensions (installed and built in, each with its connections) and the Library (every kind, also unused) | `extensions/<name>/`, and each connection where its kind keeps it |
| **Block** | something shown: fixed or live, in a chat, an item or on Home | where it stands | the message, the item, the pin |
| **Item** | work: a typed thing with a layout and an optional workflow; a draft is a parked call | Work | `work.json` |

Like Home Assistant's integrations and their entries, or Zapier's apps and their connections: two
levels, one home. An MCP server is one extension; its sign-in is its connection, shown on its page.

## The rules
1. **One home per noun.** Each noun has exactly one place in the app where it is listed and managed,
   and one store in the daemon. Other screens link to that home; they do not grow a second way to
   manage it.
2. **Reference, never copy.** A consumer (an MCP server, a plugin, the mailbox, an SSH host) refers
   to a secret, a profile field or a block by name. The value lives in its one store. Entering a new
   value is always "create a secret", then refer to it — one flow, one building block (the secret
   picker), wherever it is needed.
3. **Decided once, where it is decided.** The owner is asked once per decision, at the moment it is
   made: an extension at install, a live definition when it is first shown, a call when it is
   asked. The sheet interrupts only for what is asked now; what waits, waits in the Inbox.
4. **Declared, not coded.** Every capability arrives as data through a registry (ADR-37): a tool,
   a target, a block kind, a layout block, a widget view, a control, an item type. A new one is one
   file and one registry line per side; no switch over kinds.
5. **One way per action, every surface.** The app, the terminal UI and the CLI call the same
   workspace function. The app can do everything the CLI can; where it must not (a secret value over
   a connection that is not private), it says why and offers the other way.
6. **Secret values travel only privately.** A value goes over the wire only on a private connection
   (TLS, this machine, or a peer on the home network: a private address range, never one forwarded
   from outside); references, lists and states go anywhere the right allows.
7. **One building block per UI pattern.** A row, a log line, a sheet (fixed head, scrolling body,
   fixed foot), the page body, the picker of a secret, an LED, a hover and a press. A page composes
   them; it does not restyle them.

## Known deviations (to fix, in this order)
Audited against `integrate2` at `6812d148`. The page body, the sheet structure, hover and the scrolling
drawer have landed and are not counted. Work in flight, not counted as new: `feat/secret-sources-many`
(several named sources), `refactor/work-blocks` (work layout blocks as a registry, uncommitted), and
`feat/mcp-credential-app` (branch made, nothing committed). Each round is one branch, and each one
unblocks the next. Sizes: S is under a day, M is a few days, L is a week or more.

### Round 1: secrets in the daemon, one path each (rules 6, 1, 2, 5)
| deviation | rule | evidence | proposed fix | size | depends on |
|---|---|---|---|---|---|
| the mailbox keeps password values, and refuses a reference | 2 | `workspace.SetCredential` ("the mailbox's passwords are values"); the same password is stored twice (`internal/workspace/mailbox.go`, `SetupMail`) | the mailbox names a secret (vault or source) per half | M | — |
| secret values sit in four stores: `vault.enc`, each `extensions/<n>/secrets.enc`, `mail/secrets.enc` | 1 | `internal/workspace/secrets.go:90-94`; ADR-20 (a credential dies with its owner) | **decided by the owner:** the shards are the vault, partitioned by owner (ADR-20: a credential dies with its owner — deleting an extension's folder uninstalls it with no vault leftovers). The model says so (Secret row); the secret picker lists every shard's credentials beside the vault's and the sources' (`workspace.SecretChoices`); the Secrets page is still to come | M | — |
| nobody lists every secret in one place: the CLI walks the stores itself | 5 | `cmd/nocturn/secretset.go:170-195`; `internal/workspace/inventory.go:99` (TUI) | `workspace.SecretInventory()` (name, store, owner, consumers, has value/ref); `view` maps it; the CLI, the TUI and the app read it | M | — |
| the pairing page does not say whether its connection is private | 6 | `internal/serve/pairing.go:57`, `:116`, `:150`, `:195` (`BearerResponse`); `privateTransport` (`serve/transport.go`) now counts the home network as private | **decided by the owner:** pairing bearers may travel unencrypted on the home network; the pairing page says "not private" elsewhere | S | — |

### Round 2: one Secrets page and one secret picker in the app (rules 1, 2, 7, 5)
| deviation | rule | evidence | proposed fix | size | depends on |
|---|---|---|---|---|---|
| no Secrets page; a secret is reached from four places | 1 | Permissions (secret nodes); a source's items through its provider's page (Extensions → Vaultwarden); sign-in on Extensions (`extensions.page.html:60`) and on the extension page (`extension.page.html:52`); a plugin's credentials (`plugin-settings.ts:30-40`) | Settings → **Secrets**: every secret with its store, its source and who may use it (a link to its node), plus "New secret". Sources and accounts stay connections of their extensions (the Extension row); the Secrets page links there | L | R1 inventory |
| the credential (`shared/secrets/credential`: its line and its sheet, a-spec "Credential") is used by plugin settings, add MCP and an MCP server's page; the mailbox's password is a write-only field of its form (`extensions/built-in/mail-form.ts`), as it is a value (Round 1) | 2, 7 | a source's own login (`extensions/built-in/source-form.ts`) is its provider's declared credentials, kept beside the source and no secret of the tree, so it rightly takes no credential block; an SSH key is pasted into a new vault entry (`ssh-key-form.ts`), the credential's way without its block | the mailbox through the credential once it names a secret (Round 1); move the credential into `shared/ui` on the field block (Round 7) | M | R1 mailbox |
| a vault entry (an SSH key among them) is made from the app but not removed or edited | 5 | `cmd/nocturn/secretset.go` (`secret rm vault/<n>`); `secret.create` makes a value or an SSH key (`sshUser`) | `secret.remove` over `RemoveVaultSecret`, and an SSH key's hosts edited, on Extensions → SSH | S | — |
| no sign-out from an account | 5 | an MCP server's page has Sign in only | Sign out on the server's page, its connection's home (queued: "Extension page gaps") | S | — |

### Round 3: parity between app, CLI and terminal UI (rule 5)
| deviation | rule | evidence | proposed fix | size | depends on |
|---|---|---|---|---|---|
| the app cannot delete or rename a chat; the TUI deletes one, and the wire has both commands | 5 | `internal/tui/palette.go:313`; `serve/chat.go` `chat.delete`/`chat.rename`; no sender in `mobile/` | a chat's header menu: Rename, Delete (asks first) | S | — |
| an agent fired from the app takes no task; the TUI's `/fire` takes one | 5 | `features/automations/agent.page.ts:215-222` sends no `task` | an optional task field on Run it | S | — |
| voices: list, add and remove only in the CLI, which opens `voices.json` itself; `capture.start` is on the wire but the app never sends it | 5 | `cmd/nocturn/voices.go:62`; `serve/capture.go` | `workspace.Voices()` for the CLI; Settings → Voice lists voices, and removes and enrols them through a satellite | M | — |
| the knowledge index (index, status, ls) exists only in the CLI | 5 | `cmd/nocturn/knowledge.go:80-160` | `knowledge.*` on the wire; a Knowledge row in Settings | M | — |
| an MCP client (Claude) can be enrolled only from the CLI | 5 | `cmd/nocturn/mcpclient.go:61` → `POST /devices/agent`; Devices has no Add | Devices → "Add an MCP client" over `POST /devices` (class agent); its bearer is shown once, on a private connection only | S | R1 transit |
| a plugin's declared OAuth can be signed in only from the CLI (`--client-id`); the app signs in only MCP servers | 5 | `cmd/nocturn/oauth.go:30-90` vs `workspace.go:705` (`mcp.Auth`) | a plugin's OAuth through `Accounts().Begin` too, with its client through the picker | M | R2 |
| `nocturn ls` and `secret ls` are second implementations: they run discovery and read the stores themselves | 5 | `cmd/nocturn/cli.go:284`; `secretset.go:170` | read `view` (as the TUI does) | S | R1 inventory |
| `nocturn config` writes `SetConfig`, while the app runs `ConfigurePlugin` (which checks the form and reloads) | 5 | `cmd/nocturn/config.go:75` vs `workspace/pluginsettings.go:74` | the CLI calls `ConfigurePlugin` (or `SetConfigIn`, its offline twin with the same check) | S | — |
| `perms`, `agent accept` and `remote allow` write the file offline; the daemon sees the change only after a reload | 5 | `workspace/permedit.go:202-260` (`…In` twins); ADR-29 Open | when a daemon runs, the CLI edits through it; the offline twins stay only for a stopped daemon | M | — |
| the TUI approver is its own code beside `hitl` | 5 | `internal/tui/approver.go:48`, `:130` | keep it, but generate its option set from the same function as the broker's, with a convergence test | S | — |
| the app reads neither memory, knowledge, the tool list nor the overview's problems; the TUI board does | 5 | `internal/tui/inspect_model.go:7-18` | an Overview page from `view.Overview` (read only) | M | — |

<details><summary>Parity table: every CLI subcommand and TUI action</summary>

| surface · action | app | same workspace function? |
|---|---|---|
| `serve`, `health`, `version`, `voice` (PoC) | n/a | — |
| `pair` | joins approved in the Inbox (`pairing`) | different mechanism, same `auth.Store` |
| `reload` | `workspace.reload` (`mcp.service.ts`) | yes (`ws.Reload`) |
| `enroll --device` | no (`capture.*` unused) | HTTP `POST /capture` |
| `voices ls/add/rm` | no | CLI opens `voices.json` itself (`voices.go:62`) |
| `mcp-client add` | no | HTTP `POST /devices/agent` |
| `agent show/accept` | Permissions → request page | `AgentAccess`/`AcceptAgent` vs offline `AcceptAgentIn` |
| `perms show/set/clear`, `remote allow/show` | Permissions tree | `Permissions().SetRule` vs offline `SetRuleIn` (shared `ownerSet`) |
| `knowledge index/status/ls` | no | — |
| `auth <provider>` | MCP discover mode only (Extensions, a server's page) | discover mode yes (`mcp.Auth`); declared mode is CLI code (`oauth.go:30`) |
| `secret set <ext>/<cred>` | plugin settings (values only) | **no**: CLI `secretset.go:208` vs `ConfigurePlugin` |
| `secret set vault/<n>` (incl. `--ssh-user`) | no | `SetVaultSecret` |
| `secret rm` | plugin settings Forget (plugins only) | **no** (second implementation) |
| `secret ls` | no | **no** (CLI walks the stores) |
| `secret source add/set/remove/show` (+ sync in app) | Extensions → Vaultwarden (its provider's page) | yes (`AddSecretSource`, `UpdateSecretSource`…) |
| `ssh hosts/forget` | Extensions → SSH | yes (`KnownHosts`) |
| `config <ext> [k=v]` | plugin settings | **no**: `SetConfig` vs `ConfigurePlugin` |
| `mail setup/check` | Extensions → Mail (also edit and remove) | yes (`SetupMail`, `CheckMail`; `Workspace.SetupMailbox` edits with the stored passwords) |
| `ls` | Extensions, Automations | **no** (CLI discovers itself) |
| TUI new/open chat, submit, cancel | yes | yes (`Chats().Manager`) |
| TUI delete chat | no | yes on the wire (`Manager.Delete`) |
| TUI `/fire <agent> <task>` | Run it without a task | yes (`FireAgent`) |
| TUI approvals | approval sheet | own approver (`tui/approver.go`) |
| TUI workspace board (agents, MCP, extensions, tools, knowledge, memory, secrets, permissions) | partly (no memory, knowledge, tools, secrets list or problems) | `view.Overview` |
| TUI logs pane | no | n/a |
</details>

### Round 4: holders, one home each, and their kinds as data (rules 1, 4)
| deviation | rule | evidence | proposed fix | size | depends on |
|---|---|---|---|---|---|
| ~~**bug:** the app shows `widget:` and `watch:` columns as "Chat"~~ **fixed** (`feat/permission-overview`) | 4, 1 | was `permission-model.ts` `holderKind` falling back to `chat` | `view.PermissionHolder` carries each column's kind from `permtree.Holder.Kind` (the register `holderKinds`, cell.go); the app names and groups columns from one registry, `core/holders/holder-kinds.ts`; a kind it does not know shows under its id. Tests: `permission-model.spec.ts` ("the holders"), `TestHolderKind`, `TestPermissionTreeOf_SendsEachHoldersKind` | S | — |
| ~~**bug:** the app keys the mail target type as `'mail'`, the daemon sends `"address"`, so the app never checks an address pattern~~ **fixed** (`feat/permission-overview`) | 4 | was `pattern-input.ts` `checkPattern`, `permission-model.ts` `TYPE_WORDS` | both keyed by `TargetTypeName` (`host`, `path`, `address`, `glob`, `ssh`, as `permtree.TargetType`); the demo daemon sends `address` too. Test: `pattern-input.spec.ts` ("an address pattern") | S | — |
| holder kind is re-derived from the string in the places left | 4 | Go: `view/work_revision.go:111-119`, `work/tools.go:241`, `work/item.go:52-58`, `workspace/work.go:86`, `work_park.go:38`; TS: `approvals/words.ts` (`parseHolder`, which still calls a widget or a watch "unknown"), `work/work.model.ts:214-218`. The permission pages, the tree service and the demo read the kind from the wire or the registry (`feat/permission-overview`) | `permtree.Holder.Kind` and `core/holders/holder-kinds.ts` | M | — |
| watches have no home; a watch record is drawn among Home's widget cells | 1 | `features/home/widget-panel.ts:174` (maps every record) | Automations becomes "what runs on its own": agents, watches (later outposts), each linking to its column | M | holder registry |
| agents live in Automations, devices in Settings, widget definitions on Home, and an extension's own code only as a column | 1 | routes `automations/*`, `settings/devices`; `home/widget-panel.ts` | each lists its holders and links to the column. The tree's half is done (`feat/permission-overview`): the matrix folds holders by kind (Chat, Voice, compared holders, then one column per group), the phone has Chat, Voice and one chosen other, the node page segments holders by kind and leaves out who cannot reach the place; "own code" reads "by itself" | M | the line above |
| a profile grant to an extension is edited on the Household page as well as in the tree | 1 | `features/settings/household.page.ts:139` → `profile.grant` → `workspace/household.go:65-79` (`SetRule`) | the Household page shows who reads a field and links to the `profile/<field>` node | S | — |
| the model names the drawer as the workspaces' home, but they are managed in Settings → Workspaces (the drawer links there) | 1 | `features/shell/shell.page.ts:214` | fix this page (the home is Settings → Workspaces; the drawer switches) | S | — |

### Round 5: asked once, waiting in the Inbox (rule 3)
| deviation | rule | evidence | proposed fix | size | depends on |
|---|---|---|---|---|---|
| a widget the assistant makes is asked twice: `widget_create` in the chat, then `widget.accept` on Home | 3 | `widget.ToolKind` Ask (architecture "tools that exist"); `features/home/widget-panel.ts:209` | answering the `widget_create` call accepts its request (the question shows the request), as ADR-40's "first time it is shown" | M | — |
| the Inbox holds only approvals, pairings, work, runs and notices; agent, widget and template requests, and an extension's "left to do", wait on their own pages | 3 | `internal/serve/notification.go:134-142`; `permissions/request.page.ts:163`; `home/widget-panel.ts:107`; `extensions/template-requests.ts:94`; `extension.page.html:33` | an inbox source per request kind (`view`), each linking to where it is decided | M | R4 holder labels |
| profile fields are not asked at install; they are granted later on the Household page | 3 | `serve/library.go:36-41` (`library.install` carries `Templates` only); install review `extension.page.html:150-185` | the install review lists the declared profile fields with their cells, and `library.install` carries them (ADR-39) | S | R4 profile link |
| the approval sheet opens over any page for every new question, whoever asks (an agent, another device's chat, a remote client) | 3 | `features/approvals/approvals.ts:78-82`; `core/services/approval.service.ts:85` | **owner decides:** interrupt for this device's chat, voice and presses; everything else goes to the Inbox and a push | S | owner |

### Round 6: registries for what is still switched on (rule 4)
| deviation | rule | evidence | proposed fix | size | depends on |
|---|---|---|---|---|---|
| inbox entry kinds: Go has a source per kind, the app switches | 4 | `features/inbox/inbox.model.ts:207-256`, `:108`, `:129`, `:153-177`, `:270`; `inbox.page.ts:119-133`; `push.service.ts:39-44`; `notification.service.ts:186-188` | `INBOX_KINDS` registry (row, action, landing) | M | R5 new kinds |
| the facts an approval shows are chosen per gate kind in code | 4 | `workspace/asking.go:67-71`, `:113-116`; `policy.go:455`, `:573`; `approvals/approval-sheet.ts:92-112`, `:185-189`; `ssh-host.service.ts:43` | a facts hook on `kinds.Spec` / TS `KINDS` | M | — |
| the extension payload kinds (skill, plugin, MCP) are hard-coded outside `payloads` | 4 | `library/library.go:155-163`, `:426`, `:474`, `:488`; `library/item.go:14`, `:63`, `:82`; `view/library.go:50-52`; `serve/library.go:123-141`; `features/extensions/extensions.model.ts` (10 places); `home/home.page.ts:51-70` | a payload table read everywhere (`workspace/extensions.go:63-84`), and one in TS | M | — |
| the tree's top groups and node kinds are special-cased in the app | 4 | `permedit.go:150-175`; `permission-model.ts:361`, `:444-458`; `node.page.ts:303-316`; `node.page.html:161` | `view` sends each group's label and what it can hold | S | — |
| an item type has no registry: how a login, a value, a note or an SSH key is placed is a switch | 4 | `secret/use.go:97-130` (the source type is a registry now: `internal/secret/provider`) | an item kind table (type → placing, words) beside the provider registry | S | — |
| the device class switch is duplicated in Go and TS | 4 | `serve/capability.go:108-130`; `features/settings/devices.ts:5-32`; `device.page.ts:39-105` | `view` sends the class's words and capabilities | S | — |
| the draft call editor has its own field kinds beside `FORM_FIELDS` | 4, 7 | `features/work/call-form.ts:64-146`; `call-editor.ts:37-100` | render through `shared/form`'s registry | M | `refactor/work-blocks` |
| config field types in Go are a switch | 4 | `internal/extension/extension.go:246-255`, `:363-395` | a field registry shared with `internal/form` | S | — |
| the Inbox picks a draft by its type name, not its trait | 4 | `features/inbox/inbox.model.ts:157`, `:161`, `:241` (`type === 'draft'`) | `view` sends `parked` (the trait) | S | — |
| work layout blocks | 4 | `features/work/blocks.ts:43-80`; `work.model.ts:105-123` | *in flight* (`refactor/work-blocks`) | — | — |
| core names a tool and a package | 4 | `plugin/plugin.go:242` (`"code_run"`); mail as a built-in (`workspace/workspace.go:384-426`; `policy.go:92-97`) | `code_run` by a trait; mail stays built-in by ADR-17 (say so in ADR-37) | S | — |

### Round 7: UI building blocks (rule 7)
| deviation | rule | evidence | proposed fix | size | depends on |
|---|---|---|---|---|---|
| no text field block: about 12 hand-built fields differ in face, height (44 or 50) and focus | 7 | `discover/address-sheet.ts:31`; `extensions/add-mcp-form.ts:29`; `home/add-widget.ts:36`; `settings/household.page.ts:170-190`; `work/new-item.ts:62-141`; `work/call-editor.ts:51-98`; `shared/form/fields.ts:10` (list below) | `shared/ui/field` (label, input or textarea, hint, error), which `shared/form` and the secret picker build on | M | — |
| no secret picker block | 7 | see Round 2; `shared/form/fields.ts:121` is a typed value only | `shared/ui/secret-picker` on the field | — | R2 |
| missing blocks for patterns used on 2+ pages: quiet word, checkbox, inline LED + word, question head, page foot, long-list picker, small key, quiet button, code entry and display | 7 | list below | one block each in `shared/ui`; then replace the copies | L | the field |
| pages restyle shared blocks (25 places, including literal font sizes and `opacity` for disabled) | 7 | `automations/agent.page.scss:59`, `:82`; `permissions/tree.page.scss:39`, `:167`; `work/item-list.scss:4`; `discover/address-sheet.scss:35` (danger words); `conversation/step-sheet.scss:5` (`::ng-deep`); `shared/model/model-sheet.scss:13-32`; `shared/blocks/block.scss:158` (opacity) (list below) | a variant input on the block where one is needed, or drop the rule; a stylelint rule against page selectors on `n-*` | M | the missing blocks |
| pages build rows, LEDs, keys and empty states by hand | 7 | drawer `shell/shell.page.ts:133`, `:171`; matrix `permissions/tree.page.html:188`; `conversation/tool-frame.ts:23` (an `ion-accordion` as a log line); `blocks/list-view.ts:18`; `voice/voice-screen.html:3`, `:25`, `:35`; `blocks/problem.ts:7`; `automations/agent.page.ts:69`, `:121` (list below) | `n-row`, `n-log-line` with an expandable body, `n-led`, `n-state`; the work blocks are *in flight* (`refactor/work-blocks`) | L | the missing blocks |
| a sheet with a second close key; a sheet whose primary key sits outside its foot; a Remove that is not the destructive key | 7 | `settings/devices.page.ts:113` ("Done"); `permissions/node.page.html:277`; `settings/household.page.ts:198`; `shared/media/viewer.ts:85` | the sheet's dismiss and `[foot]`; `n-button small kind="destructive"` | S | — |
| dead code | 7 | `features/chat/components/chat-row.ts` (nothing uses it) | delete it | S | — |

<details><summary>Rule 7 evidence (paths under mobile/src/app)</summary>

- **Restyles:**
  - rows and values: `automations/agent.page.scss:59` (kind column 56px), `permissions/tree.page.scss:39`, `permissions/node.page.scss:79`, `work/item-list.scss:4`, `work/work.page.scss:1`, `settings/household.page.scss:68`, `shared/model/model-sheet.scss:13-32`
  - LEDs, log lines and section heads: `permissions/tree.page.scss:167`, `shell/shell.page.scss:177`, `:200`, `chat/components/failed-turn.scss:4`, `shared/conversation/message.scss:116`
  - keys, buttons and selectors: `automations/agent.page.scss:82`, `settings/settings.page.scss:1`, `voice/voice-screen.scss:148`, `:197`, `discover/discover.page.scss:30`, `pair/pair.page.scss:50` (quiet button)
  - other blocks: `discover/address-sheet.scss:35` (note in danger), `pair/pair.page.scss:30` (`ion-input-otp`), `shared/conversation/step-sheet.scss:5`, `tool-frame.scss:116`, `voice-note.scss:19`
  - literal sizes and opacity: `settings/settings.page.scss:9` and `shell/shell.page.scss:187` (literal sizes); `permissions/node.page.scss:75`, `shared/blocks/block.scss:158`, `cell.scss:102` (opacity)
- **Built by hand:**
  - question heads: `approvals/approval-sheet.ts:50` (in the `[head]` slot, but its styles copy `sheet.scss`), `shared/widgets/request-sheet.ts:49`, `voice/voice-screen.html:35`
  - LEDs: `voice-screen.html:25`, `composer/composer.scss:99`, `blocks/problem.ts:7`, `blocks/cell.scss:28`
  - inline LED + word: `permissions/node.page.html:33`, `extensions/extension.page.html:70`, `settings/secret-source.page.ts:43`, `permissions/request.page.html:26`, `automations/agent.page.ts:110`
  - rows: drawer `.cr` and `.dest` (`shell.page.ts:133`, `:171`), matrix rows (`tree.page.html:188`), `work/blocks.ts:58`, `:114`, `blocks/list-view.ts:18`
  - log lines: `tool-frame.ts:23`, `message.ts:156`
  - keys and quiet words: `failed-turn.ts:16`, `blocks/block.scss:57`, `html-view.scss:22`, `cell.scss:37`, `widgets/control.scss:10`, `:63`, `permissions/node.page.html:116`, `automations/agent.page.ts:98`, `work/item.page.ts:100`, `:122`
  - empty states: `automations/agent.page.ts:121`, `home/home.page.ts:213`, `blocks/list-view.ts:33`, `blocks/block.ts:205`, `form/form.ts:48`
  - notes: own `<p class="note">` in `extensions/extensions.page.html:81`, `:108`, `settings/devices.page.ts:86`, `settings/notifications.page.ts:57`, `permissions/request.page.html:36`, `permissions/node.page.html:183`
  - checkboxes: `work/item-list.scss:20`, `work/blocks.scss:75`
  - long-list pickers (native `<select>`): `settings/household.page.ts:91`, `:116`, `permissions/node.page.html:252`, `shared/form/fields.ts:76`
  - page feet: `extensions/extension.page.html:198`, `permissions/request.page.html` (`ion-footer`), the tree's legend
  - pairing codes: `inbox/inbox.page.html:33` and `settings/devices.page.ts:58`
  - cards: `automations/agent.page.ts:69`, `:81` (the spec has no cards)
  - colour: `work/item.page.ts:180` (the words turn danger)
- **Secret entry today:** a write-only field of the shared form (`shared/form/fields.ts:121`) for a plugin's credential, a source's credentials (drawn from its provider) and the mailbox's password; an SSH key's masked text area (`extensions/built-in/ssh-key-form.ts`); add MCP points to the CLI (`add-mcp-form.ts:51-56`); OAuth sign-in buttons in two places; pairing uses `ion-input-otp` directly.
</details>

<details><summary>Homes per noun, as found</summary>

- **Workspace**: listed and managed in Settings → Workspaces; switched in the drawer. Store `workspaces/<name>/`. One home (the model's wording is off).
- **Holder**:
  - chat and voice: Permissions columns; voice also on Settings → Voice (read only, with a link).
  - agents: Automations, the agent page, the request page and a column.
  - remote devices: Settings → Devices and a column. Enrolled only by the CLI.
  - widgets: Home cells, template requests on the extension page, and a column (mislabelled).
  - watches: no home; shown among Home's cells.
  - an extension's own code: a column only.
  - Stores: `permissions.json`, `devices.json` (process-wide), `agents/`, `widgets.json`.
- **Place**: Permissions (nodes). Profile fields also on the Household page (grants).
- **Grant**: the tree's cells. Second editors: profile grants (Household), `agent.accept`, `widget.accept`, `widget.acceptTemplate`, `grant.forget`, `permission.end`. All of them write `permissions.json` through `SetRule`/`Forget`: one store, several doors.
- **Secret**:
  - App: Permissions (nodes), the sources on their provider's page (Extensions → Vaultwarden), sign-in on Extensions and on the extension page, an SSH key on Extensions → SSH, the mailbox's password on Extensions → Mail, and the credential (`shared/secrets`: add MCP, an MCP server's token, a plugin's credentials), whose sheet takes a pasted value into a new vault entry or uses a secret that may go to the consumer's host.
  - CLI only: removing a vault entry.
  - Stores: `vault.enc` (vault entries, source credentials), `extensions/<n>/secrets.enc` (credentials, references, OAuth tokens and clients, an OAuth client secret from `mcp.add`), `mail/secrets.enc`, and the sources.
  - The plugin key "as a plain setting" is fixed: Tankerkönig's key is a declared credential (`catalog/extensions/fuel-prices/plugin.json:23-24`).
- **Extension**: Extensions (installed, and built in: SSH, Mail and a page per secret-source provider, each listing its connections with add, edit and remove) and the Library, with the add-MCP page. The Library does not list the built-in ones yet (queued). Store `extensions/<n>/`. Its settings on the extension page; its profile grants on Household (second home).
- **Block**: chat messages, work items, Home. Home widgets are records in `widgets.json`, not pins of a block (ADR-40 step 3, queued).
- **Item**: Work. The Inbox lists the waiting ones with links. Store `work.json`. One home.
- The demo backend (`mobile/src/app/core/demo`, about 6,700 lines) re-implements every command in TypeScript. It is not a surface, but every new command needs its twin there.
</details>

<details><summary>Secret values on the wire (rule 6)</summary>

| command | carries | private enforced |
|---|---|---|
| `secretsource.add` | the credentials its provider declares (a Vaultwarden's four) | yes (`serve/secretsource.go`) |
| `mail.setup` | the mailbox's password, when one is typed (an edit without one carries none) | yes (`serve/mail.go`) |
| `plugin.configure` | `secrets` (credential values) | yes (`serve/plugin.go`) |
| `mcp.add` | `oauth.client_secret` | yes (`serve/mcp.go`), kept in the server's shard |
| `secret.create` | a new vault entry's value, or an SSH key's private key | yes (`serve/secret.go`) |
| `auth.callback` | an OAuth code (single use, PKCE-bound) | no; acceptable |
| `POST /pair`, `/join/confirm`, `/devices`, `/devices/agent` | a device bearer | no (pairing has no TLS; owner decides) |
| `approval.*`, `plugin.settings`, `secretsource.list`, `secret.list`, `secret.bind` | aliases and states only | n/a |
</details>
