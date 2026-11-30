# Nocturn — Architecture Decision Records

> **A record here is a decision, not a manual.** Problem, decision, the reason that carries it, what
> was rejected — and a pointer to where the mechanism lives. If a paragraph explains *how* something
> works, it belongs in `.agents/docs/` or in the package's doc comment, not here.
>
> Read this before reversing a decision. Add one when you make a new load-bearing choice.

Status: **decided** (still just a decision) · **realized in `<pkg>`** (built).

---

## ADR-1 — One isolation gate: WASM/wazero
*Realized in `sandbox` + `script`.*

**Problem.** Foreign code has to run; each runtime that can run it is a security door to keep straight.
**Decision.** WASM/wazero is the only one. Polyglot comes from compile stages (JS/TS → QuickJS-in-WASM).
Code execution is first-class, and a pure compute transformation needs zero permissions.
**Why.** A second in-process interpreter (goja) means no memory isolation and a second door — sprawl.
**Detail:** `go doc ./internal/sandbox`, `go doc ./internal/script`.

## ADR-2 — Native effects are host tools, not guest code
*Realized in `internal/tools`; `exec` deliberately absent (ADR-7).*

**Problem.** WASM cannot exec binaries, and the effects an assistant needs are exactly the ones that
touch the OS.
**Decision.** Rebuild the common effects natively in Go (`http`, `dns`, `ping`, `file`). The model
calls them directly — the same gated tools the script interpreter and plugins reach through.
**Why.** One implementation, one gate, one audit point, whoever is calling.
**Detail:** `.agents/docs/architecture.md` (the tool table).

## ADR-3 — Distribution borrowed from IronHub, simplified
*Decided; realized for the catalog in `library` (see ADR-19).*

**Decision.** Git monorepo + an index of url + sha256 + release assets. No OCI. Tool (wasm) / skill
(Markdown) split, plus code signing, which IronHub has none of.

## ADR-4 — Dynamic target-gating, not a static allowlist
*Realized in `agentkit/gate` + the target-checking tools in `internal/tools`; what decides an action
is the permission tree since ADR-29.*

**Problem.** The risky part of a call is its *target* — which host, which path — and that only exists
at call time. A per-tool allowlist cannot express "ask about the unknown".
**Decision.** The unit of decision is an **action**, `Action{Kind, Target}`, evaluated per call. Known
target → auto-allow; unknown → mandatory out-of-band HITL. An answer is remembered at the scope the
human picked: this session, or always.
**Why.** `Kind` is a tool name *or a shared axis* — `http_read`, `http_write`, `ping` and `dns_resolve`
all check `"net"` — so one target type and matcher serve the axis. Since ADR-29 an answer is
remembered per tool and holder, not per axis.
**Detail:** `.agents/docs/permissions.md`, `go doc ./agentkit/gate`.

## ADR-5 — Host-managed credentials; the guest never sees the token
*Realized in `secret` + `secret/oauth`.*

**Decision.** The host runs the OAuth flow and refresh and injects the Bearer at the boundary. The
guest learns only that a secret *exists*.
**Why.** A value the guest can read is a value the guest can exfiltrate; presence is all it needs to
decide whether a call is possible.
**Detail:** `.agents/docs/permissions.md` (credentials), ADR-20 (lifetime and ownership).

## ADR-6 — Product identity: a secure personal assistant, NOT a coding agent
*Decided.*

**Decision.** Assistant-first by default. Coding navigation (grep/read/edit/git plumbing) is covered —
without `exec`.
**Why.** The moat is the *combination*: mandatory out-of-band HITL + WASM isolation + per-action gating
+ single binary. Every step toward a full coding agent (ambient `exec`, local MCP servers, sandboxing a
Node/Python runtime) erodes exactly that and makes Nocturn a worse Claude Code. "Whatever coding agents
use" is the wrong yardstick.
**Not irreversible.** The `exec` escape hatch (ADR-7) can be added later without flipping the default.

## ADR-7 — Tool taxonomy: the 3-bucket compass
*A + B realized (`script`, `internal/tools`, `plugin`); C deliberately unbuilt.*

**Decision.** Classify by what a tool *does*, not by "it's a CLI":

| | | |
|---|---|---|
| **A** | local read/compute (grep/find/ls/jq/text) | `code_run` in the QuickJS sandbox, or `file_search` — **zero new permissions** |
| **B** | API-client "CLIs" (gh, aws, stripe, curl) | a plugin over `http_read`/`http_write` + a host-injected token |
| **C** | real arbitrary exec (npm test, go build) | the **only** `exec` escape hatch — OS sandbox + allowlist + HITL, never the default |

**Why.** A + B cover the overwhelming majority without `exec`, and B is *safer* than the real CLI: the
token is host-held, the cage bounds the call, writes are gated.

## ADR-8 — Kernel-vs-plugin boundary: expressible through the primitives? → plugin
*Decided; `plugin` realized.*

**Decision.** The host stays a minimal kernel: gate + HITL + interpreter + the primitives that need a
real syscall (`http`, `file`, `dns`). Everything expressible through those is a plugin — git is `file`
on `/work` plus `http` for push/pull; gmail and github are `http`.
**Why.** Trusted first-party code in a plugin buys no isolation, but keeps the TCB small, gives one
uniform extension model, and makes the thing signable and versionable. That outweighs the sandbox
overhead.
**Rejected.** `wasm-git`/libgit2 (Emscripten↔wazero break) and any CGo. git would be go-git built
`GOOS=wasip1 GOARCH=wasm`.
**Costs accepted.** WASI-FS is slower; a plugin writes its own HTTP transport; local git FS-ops run over
the confined `/work` mount rather than per-op HITL.

## ADR-9 — MCP line: remote (HTTP) YES, local (stdio) NO
*Realized in `mcp` (+ `mcp/authflow`).*

**Decision.** Remote MCP servers only.
**Why.** Local stdio-MCP is a foreign **process on your machine with your rights** — the supply-chain
threat we exist to avoid. A remote server runs no code locally, so it is architecturally identical to
"call an HTTP API" and needs no sandbox: `tools/list` for specs, `tools/call` as a gated network action,
OAuth host-injected, results leak-scanned and untrusted. It also opens the hosted-MCP ecosystem without
bending the model.
**Worth remembering.** The largest assistant ecosystem is Markdown skills, not MCP — adopted safely
un-sandboxed because a skill acts only through gated tools (ADR-10).
**Detail:** `go doc ./internal/mcp`.

## ADR-10 — The workspace is the portable unit; the LLM inhabits only `mnt/`
*Realized in `workspace` + the workspace-confined `file_*` tools.*

**Problem.** State needs somewhere to live, and the model needs somewhere it cannot reach.
**Decision.** No DB — the workspace folder IS the state, copyable and git-able as a whole. `mnt/` is the
only thing the LLM sees; agents, extensions, `permissions.json`, `PERSONA.md` and the vault sit outside it.
**Why.** The control-plane/data-plane split is **structural — mount scope, not a deny rule**. The model
cannot write what is not in the mount, so self-modification is solved by construction. Severity is not
uniform: a self-written *skill body* grants no authority (the gate reads no skills, `allowed-tools` is
ignored), while `permissions.json` is load-bearing — a model that could write it could grant itself
standing permissions and silence HITL. That is why the rules live in the workspace, not `~/.config`.
**Where "a skill grants no authority" stops.** A `manifest.json` is not text: it tells the host to stamp
a stored secret onto every request to a host it names, ambiently (ADR-20, ADR-19).
**Detail:** `.agents/docs/architecture.md` (the workspace layout), `.agents/docs/permissions.md`.

## ADR-11 — agentkit is a separate, zero-dependency, policy-blind module
*Realized in `agentkit` + `agentkit/{gate,runtime,openai,gemini}`; extraction into its own repository is
still open.*

**Problem.** Engine and security boundary in one package made the engine un-publishable and blurred
which half the security lives in.
**Decision.** The engine is its own module; nocturn is one consumer. Three constraints keep the split
honest: **zero dependencies in the core** (every provider, transport and storage concern is a port),
**the core is policy-blind** (gating is a wrapper, ADR-4), and **a sub-agent is a tool**, not a
subsystem.
**Why the policy-blindness specifically.** A Gate/Decision type inside the loop would tie every future
consumer to nocturn's permission model and put the security decision inside the component the LLM's
output flows through. What a consumer's policy needs from the engine is handed to it without meaning:
the ctx a check runs under and the calling tool (`agentkit.CallingTool`, ADR-29).
**Detail:** `agentkit/DOCS.md`, `.agents/docs/architecture.md`.

## ADR-12 — Retrieval: documents in the mount, the index outside it, embeddings remote
*Realized in `knowledge` (+ `knowledge/embed`).*

**Decision.** The corpus lives at `mnt/knowledge/`; the index does not follow it in.
**Why.** Documents are *data* — they enter the prompt only when a tool goes looking, and putting one
there grants nobody anything (ADR-10's argument about a skill body). The index is host state, and a
model that could edit it could point a search result at text that is not in the file. So the index sits
beside `permissions.json`.
**`knowledge_search` is ungated** on the argument that already leaves `memory_read` and `skill_read`
ungated: context, never authority, reaching nothing `file_read` could not. The one thing worth stating
is that answering EMBEDS the query — host configuration with the same standing as the endpoint already
reading every message, decided once by configuring an embedder.
**What comes back never claims an author.** `file_write`, and therefore an injection, can put a document
in the mount. Results are framed as quoted file content, explicitly not instructions and explicitly not
something the user wrote.
**The remote embedder is a conceded trade.** Indexing sends documents to a third party. A local model
would remove it, but a sentence-transformer needs a transformer's operator set plus a tokenizer — a
project, not a slice (`internal/onnx` runs a convolutional network, which is a different size of
problem). The honest position is a port, a remote adapter behind it, the leak scanner in front of it,
and saying so. The document reader is a port for the same reason.
**Detail:** `go doc ./internal/knowledge` (chunking, hybrid cosine+BM25 fused by reciprocal rank
because the two scores share no scale).

## ADR-13 — The terminal is a full-screen surface, and it OWNS the screen
*Realized in `tui` (+ `tui/transcript`, `tui/logring`).*

**Problem.** The REPL printed the conversation to stdout while slog printed diagnostics to stderr; on
one terminal the two interleave — an answer with a timestamp glued into it, an approval prompt scrolled
away. Running the chat at WARN was not a fix but a decision to stop looking.
**Decision.** `internal/tui` is a full-screen alternate-screen app and the only writer to the screen.
Diagnostics go to a file and an in-memory ring the log pane opens on. It refuses to start without a TTY
rather than degrading.
**Why the shape holds.** It is `serve`'s **sibling**, not its replacement: both sit on the `workspace`
facade, both fold the same event stream, neither knows the other exists — which is what keeps the
terminal from growing a second, quieter model of a chat. And the fold is a **package, not a renderer**:
`tui/transcript` is a deliberate port of the mobile client's `chat-model.ts`, pinned to it by a
convergence test across the two languages (`internal/serve`'s `TestConvergence_FixtureIsCurrent`
writes a stream through the real wire encoder and the Go fold's view after every step;
`convergence.spec.ts` folds the same frames in the app and must agree), because two clients folding
one stream is where drift is silent and expensive.
**Two consequences worth recording.** `Ctrl+C` cancels the turn and does not quit — in a full-screen UI
"stop what you are doing" and "kill the program" are plainly different requests. And a terminal approval
has **no timeout**, unlike `hitl`'s two minutes: out of band nobody may be looking, here somebody is,
and a deadline would only refuse what the reader was still reading.
**Detail:** `.agents/docs/workflow.md` (keys), `.agents/docs/pitfalls.md` (go-tui and `.gsx`).

## ADR-14 — The explainers are rendered from code (Remotion), outside the binary
*Decided; `media/`.*

**Problem.** What is hardest to explain is not the structure but the *order*: a turn arrives, the model
asks, `gate.Check` turns that into an action, the ask leaves the machine, a human answers elsewhere, and
only then does the effect happen. Static pictures say the nouns and drop the verbs.
**Decision.** `media/` is a Remotion project rendered to video by CI: its own `package.json`, outside
`go.work`, never imported, never linked. Rendered files are not committed.
**Why.** The source is text — reviewable in a pull request, diffable, fixable by editing one line. A
timeline editor would make the explainers the one part of this repository that cannot be reviewed. A
composition can also read the schema `docs/` already validates against, so an explainer cannot quietly
name tools that do not exist.
**Why outside the build.** Nocturn's identity is a single Go binary with no foreign runtime; a React
project in the tree reads as a breach of that until someone says otherwise. The claim is about what
ships, and no explainer ships.
**Licensing is a headcount question.** Remotion's Free License covers up to three people; from four it
is a paid Company License, and open source does not enter into it. Re-check when the set of people who
render changes, not when the code does.

## ADR-15 — A workspace is cut in two by what may not exist twice
*Realized in `internal/workspace/{workspace,snapshot,lifecycle}.go`, `agentkit/view.go`.*

**Problem.** Discovery ran once at `Open`, so adding a skill or an MCP server meant restarting the
daemon — untenable the moment a phone can add one. Reopening does not work in either order: close-then-
open leaves seconds with no workspace, open-then-close puts two vaults on one `vault.enc`.
**Decision.** Split by what may not exist twice. **Durable** (one vault handle, one timer per reminder,
one chat store, one index, one injector) is built once by `Open`. **Derived** (agents, skills, plugins,
MCP servers, the toolset, the per-agent runtimes) is a `snapshot`, published with one atomic store.
**Why one pointer, not a field per concern.** `Inventory` reads the tool list and the MCP list together;
two guarded fields let a reader land between the writes and report a workspace that never existed. One
swap makes that unrepresentable, and a failed rebuild leaves the previous snapshot standing for free.
**The turn, not the session, is where a new snapshot takes effect.** An open conversation sees a new
skill in its next message; a turn already running keeps the set it was handed, because the model plans
against a tool list and a tool must not vanish between two calls it decided to make together. **Agent
runs are the deliberate exception** — a run keeps the cage it fired under, since widening an authority
boundary mid-run, unattended, is the one place "immediately" is the wrong answer.
**Rejected.** A filesystem watcher (a dependency, recursive watch management, events dropped under load
— and a periodic reconcile needed anyway as the backstop; `internal/knowledge` made this call first) and
a ticker (it would re-run every MCP handshake against other people's servers on a schedule). So a reload
is asked for.

## ADR-16 — A workspace's folder name is its identity; its title is a label over it
*Realized in `internal/workspace/{meta,registry}.go`.*

**Problem.** A workspace shows a name on a screen and somebody will want to change it. Renaming the
folder is the obvious implementation and it destroys credentials **silently** — the folder name is the
input to the vault key and to every shard key, so a rename makes them undecryptable with no error until
something reaches for a token.
**Decision.** Identity is the folder, permanently: the key input, the `ws` field on every wire command,
the `ws=` on every log line. The title lives in `workspace.json` and changes freely.
**Rejected.** A stable id in `workspace.json` with keys derived from it. Renaming would become trivial
and correct, and key derivation would then depend on a mutable file *inside* the thing it protects. What
renaming buys is a prettier directory name.
**Deletion follows.** The folder is every conversation, every note and a vault, and it is being removed
from a list on a phone — so it is **moved** to `.trash/<name>-<unix>`. A dot-directory, because the
registry's scan skips those.

## ADR-17 — Mail: reading is context, sending is its own Kind aimed at the recipient
*Decided; realized in `mail`.*

**Decision.** Reading is ungated. Sending gates on `mail.SendKind` with the **recipient address** as
Target, one check per address, and asks in the base policy too.
**Why reading is ungated.** Same reading as `memory_read` and `knowledge_search`: context, never
authority. Asking permission to look into one's own inbox buys nothing — the risk of a mail is not that
it was read but that it is *foreign text*, the plainest injection channel in the tree, defended where
the injection would have its effect plus ingress redaction.
**Why the recipient is the Target.** The Target of a net action is the host, and the host of an SMTP
submission is one's own provider: a remembered yes for `smtp.provider.de` would cover every future
message to everyone. This deviates from `FileKind`, where read and write share one Kind, and the
deviation is the point — there a path bounds both directions, here `mail · chef@firma.de` would not tell
a person whether something is being read or sent.
**Why it asks in the base policy.** The argument that an interactive transcript makes approval "before
instead of after" holds for a note on disk and collapses for a mail: there is no after.
**Dependencies.** `emersion/go-imap/v2` + `go-message`, pinned, `net/smtp` for submission. Rejected: our
own client on the `internal/mcp` precedent — the hard part of mail is not the protocol but MIME, which
we would have had to borrow anyway, leaving the difficult half foreign and the easy half hand-written.
**Not folded into the knowledge index.** `knowledge_search` is ungated because the corpus is what the
household itself filed. A mailbox is the opposite: anyone who knows the address can write to it, so
indexing it hands every sender a write into the retrieval corpus — surfaced at a moment the attacker
picks, with rank fusion erasing which corpus a hit came from. Keeping an index current would also need UIDVALIDITY, deletions and moves — a sync
engine, against a directory walk — while server-side `SEARCH` costs one command and copies nothing. Open door: a mail-specific index with its own provenance, never fused into one ranking.
**Detail:** `go doc ./internal/mail` (the pooled IMAP connection, per-message SMTP, the two vault
entries, why the username stays out of the vault), `.agents/docs/permissions.md`.

## ADR-18 — A device class is a fact about a device, never a value on the wire
*Realized in `internal/serve/{capabilities,origin}.go`, `internal/auth`.*

**Decision.** `manage` is a **capability, not a gated action**. A class is **derived** from what a holder
already sends, interpreted in one function, and never transmitted.
**Why manage is not gated.** The gate exists for the model acting under smuggled instructions, judged by
a human on a device the injection cannot reach. A device adding a workspace is the opposite shape — a
human command from an authenticated device — and routing it through the broker would ask the phone to
confirm what the phone just tapped. The precedent is `device.forget`.
**Why the class is not on the wire.** A value the client controls is not a fact about the client.
**Why the origin check needs the host check first.** Comparing `Origin` to `r.Host` is self-referential,
since whoever owns a DNS name owns both. That bypass was *measured* before `hostOK` existed. So the Host
must be un-rebindable first — an IP literal, `localhost`, or `.local` — and a real hostname, being
indistinguishable from the attack, is named once by configuration.
**Why every TTL needs a second chance.** The bootstrap code was armed once for five minutes and missing
it had no exit but deleting `devices.json`. One bit could not tell "join is the way in" from "there is
no way in", so `daemon.json` carries two.
**A browser is still not a second device** for the unattended case: no push provider carries one.
**Detail:** `.agents/docs/permissions.md` (classes, capabilities, the origin rules).

## ADR-19 — Text needs TLS, code needs a key, and the signature covers the pitch
*Realized in `internal/library`, `internal/serve`.*

**Decision.** Instructions are carried by one configured TLS host with every payload inline. Code is
additionally refused unless an Ed25519 signature verifies over identity, the digest of every payload,
**the listing** and **a serial**. The requirement is tied to the SOURCE: a file or loopback needs none, a
remote catalog does; a signature that is present must verify either way.
**Why the listing signs too.** A person picks by it, so a taken-over host could otherwise rebrand a
signed mail plugin as "calendar sync, no mail access" while the artifacts stayed ours.
**Why the serial signs too.** A signature says "we published these bytes", never "this is current".
Without something monotonic, a withdrawn entry can be served forever.
**Why source, not content, decides.** A signature substitutes for a channel, and a file on this machine
is not a channel — whoever can write it can drop the folder into `extensions/` directly.
**What it deliberately does not rest on.** A person reading a body first: nobody spots a subtle
instruction in four thousand tokens on a phone. The controls that hold are ADR-10 and the gate on the
first call.
**What it does not cover.** What the manifest *asks for* — `uses`, `credentials`, `oauth`. That triple is
the review surface a client must show.
**Two consequences.** The fetch is host egress (no model output flows into it, so no gate) and is lazy,
which is what lets it be on by default. And `library.install` names an entry, never carries one — a wire
form with a skill body would be a way to put arbitrary text into every system prompt of every turn.
**Known limits.** First sight of a plugin has nothing to compare a serial against; a plugin *removed*
from a catalog would need a signature over the set to detect, which would put the key in the path of
every publish.
**The shop's claims.** The pitch, the publisher and the example a card shows are part of the listing
and signed when present; the shelf and featured are arrangement, not signed (ADR-37, "The catalog is a
shop").
**Detail:** `.agents/docs/permissions.md`, `internal/library/freshness.go`.

## ADR-20 — A credential belongs to what declared it, and dies with it
*Realized in `internal/extension`, `internal/workspace/extensions.go`, `internal/secret`.*

**Problem.** A workspace-wide `bindings.json` and `NOCTURN_SECRET_*` env vars both bound a credential to
a host nobody had declared, and both outlived whatever used them.
**Decision.** One declaration shape, one registration, one storage — the shard beside the folder — and
the host is *in* the key, so re-pointing an extension at another host does not find the old token.
Removing an extension revokes the remembered net grant for that host.
**Why the revocation.** A grant records what, never why. Once the thing is gone the answer stands alone,
and the next server on that host would inherit a yes nobody gave it. It cuts both ways, and being asked
once more is the cheap side of that trade.
**Why config values are validated on the way out too.** They are substituted into text the model reads
on every turn.
**Detail:** `.agents/docs/permissions.md` (the grammar, the discovery-pass ordering).

## ADR-21 — No machinery, no permission: the gate fails closed
*Realized in `agentkit/gate` (`Check`, `Open`), `agentkit/runtime` (`WithoutGate`).*

**Problem.** `gate.Check` on a ctx without machinery returned nil: gating was opt-in per install.
Every effect tool calls `Check` itself, so a single path that forgot `gate.With` — a new surface, a
runtime built without `WithGate`, a context made by hand — ran every effect ungated, silently. The
one production path that relied on it on purpose (the MCP startup handshake) said so only in a comment.
**Decision.** A ctx without machinery, or machinery without a Policy, is denied with
`ErrDeniedUnconfigured` and logged as an error. Running ungated is explicit: `gate.Open(ctx)`, or
`runtime.WithoutGate()`. The MCP handshake no longer needs either: an `mcp.Conn` does not gate its
own setup (`Connect`, `Tools`: the operator's configuration, confined to the server's host) and gates
every tool call, whatever context it arrives on.
**Why.** "A forgotten field must never mean allow" is the rule everywhere else in the tree (`Recall`'s
zero value, a nil Approver). A wiring mistake should break a feature loudly, not remove the boundary
quietly. The base policy is unchanged: ask on net and file, allow otherwise.
**Detail:** `go doc ./agentkit/gate` (`Check`, `Open`).

## ADR-22 — A Kind is registered once, and an unregistered one is denied
*Realized in `internal/kinds`, `internal/workspace/policy.go`; each Kind's Spec beside its constant.*

**Problem.** What a Kind may do lived in three switch statements (`policy`, `agentPolicy`,
`voiceAllowed`). A new Kind meant editing each, and forgetting the first made it allowed: the
default branch said allow.
**Decision.** A Kind states its rules once, as a `kinds.Spec` beside its constant (attended,
unattended, voice), with the reason on the Spec. The workspace builds one register in `Open`, and the
policies are read from it; none of them names a Kind. A Kind checked with a Target that is not
registered is denied in every policy. A Kind is the key clients translate: no label lives in Go.
**Why the denial is safe.** A tool's own name, which every call is checked on (ADR-21's sibling, the
name guard), carries no Target, so the two are told apart structurally: the name still runs, and
what it does meets the Kinds it checks.
**Rejected.** Self-registration in `init()`: it hides the list, and the tree has no `init()`. A
package-level register: it hides the dependency the policies have on it.
**Detail:** `go doc ./internal/kinds`, `.agents/docs/permissions.md`.

## ADR-23 — Every tool result passes the leak scanner, in one place
*Realized in `agentkit` (`ResultFilter`), `agentkit/runtime`, `internal/voice`, `secret.Scanner.RedactResult`.*

**Problem.** Ingress redaction was each tool's job: the HTTP tools and DNS redacted what came back,
and a tool that forgot to (a plugin's result, a file the model reads, an MCP server's error text)
handed a stored secret to the model and into the transcript.
**Decision.** agentkit carries a neutral `ResultFilter` on the ctx, applied by `ToolSet.Call` after a
tool ran, before the caller and the `ToolEnd` event see the result. Every runtime the workspace builds
installs `Scanner.RedactResult`, and the voice driver, which calls tools directly, applies the same
filter. A redacted error keeps the original underneath, so `errors.Is` still works.
**Why in the engine.** It is ADR-21's argument for the name check again: a guarantee that holds
because of where it sits, not because every tool remembered it. The tools' own redaction stays; the
filter is the floor under it, and redacting twice changes nothing.
**Detail:** `go doc ./agentkit` (`ResultFilter`, `FilterResult`).

## ADR-24 — The agent loop stays our own, measured against what exists
*Decided 2026-11-28; ADR-11 is the shape, this is why no framework replaces it.*

**Problem.** The loop itself is commodity, and Go now has agent frameworks with tool loops, sub-agents
and MCP. ADR-11 rejected only langchaingo (290 dependencies, its own loop around our security); the
obvious candidates were never measured.
**Measured** (current releases, a scratch module per candidate importing only agent, runner, tool and an
OpenAI-compatible model): ADK for Go v2.8.0 pulls 39 modules into the binary (grpc, protobuf,
OpenTelemetry, Google Cloud auth); Genkit Go v1.14.0 30; Eino v0.9.23 27, including a runtime code
generator and a personal fork of the OpenAI client; anthropic-sdk-go v2.15.0 18 for a loop that is
Anthropic-only and beta; openai-go v3 6, with no local loop at all. agentkit's core pulls none.
**What none of them has.** A turn clock that stops while a human approves on another device; token,
time and spawn budgets shared across a whole sub-agent tree; a tool set fixed for the turn that is
resolved fresh per turn. ADK comes closest on the gate (a before-tool callback that reaches sub-agents
and returns a denial to the model), but its own approval ends the run and resumes it later, cannot
resume inside a sub-agent, and brings its runner, session service and telemetry.
**Decision.** Keep agentkit. Borrowed instead: an unknown tool answers with the tools that exist
(from ADK), and a tool whose plugin a reload replaced keeps working for the turn that holds it
(pinned by a test).
**Deferred.** openai-go v3 as the OpenAI adapter's client (first-party, five more small modules), and
extracting agentkit into its own repository: a published general loop competes with Google's and
Firebase's; what is distinct is the gate, and that is nocturn.

---

## ADR-25 — A remote agent is a party of its own: it calls what is exposed, and asks first
*Realized in `internal/mcpserver`, `internal/serve` (`/mcp`, `ClassAgent`), `workspace.CallRemote`.
What is exposed and what asks is the device's column of the permission tree since ADR-29, which
replaced `mcp-server.json`; answers for a remote device are not remembered.*

**Problem.** An MCP client such as Claude on claude.ai is useful exactly where nocturn is careful —
tools that reach the household — and it is a model somebody else runs, reached over the internet.
**Decision.** Nocturn serves MCP (Streamable HTTP, stateless, tools only) at `/mcp`. A client holds a
device credential of its own class, `agent`, whose one capability is calling tools: it answers no
approval, enrols, administers and records nothing. A workspace exposes nothing until
`mcp-server.json` (outside the mount) lists tools; `code_run`, if listed, reaches only the listed set.
Every call runs under the remote policy: Kinds follow their unattended rule, and the first use of
every tool — ungated reads included — is asked of a person, rememberable.
**Why the reads ask.** Inside the household's own chat a read is context; for a remote party it is
the channel out. Asking once per tool, with "always" on offer, is the cost of not making every file
and every mail a silent export to another provider.
**Rejected.** Exposing the base set by default; a separate gate for remote calls (the same grants and
the same approver keep one place a person decides); OAuth for now (a static bearer, revocable by
forgetting the device, is what the connectors take today).
**Detail:** `nocturn mcp-client add` in `docs/run/cli.md`.

## ADR-26 — What a surface shows is computed once, in `view`, and the view is the wire
*Realized in `internal/view`; rendered by `internal/tui`, sent by `internal/serve`.*

**Problem.** The terminal and the app show the same things of a workspace — which servers are down,
what is installed, the chats, the grants. Each surface worked them out for itself (the terminal from
domain types, the daemon by copying them into structs of its own), so the same question had two
answers in two places that could drift apart, and two sets of interfaces onto the workspace.
**Decision.** `internal/view` maps every domain value a surface shows into a plain struct, once, and
both surfaces take that struct: `tui` renders it, `serve` sends it. The structs carry the json tags
the app reads them by, so they are the wire format; `serve` keeps only what is its own (the message
envelope, the commands, their replies). `view` reads through small roles it defines, which the
workspace plays without importing it. Facts are here, presentation is not: a reason is one string,
wrapped and capped by the terminal, laid out by the app.
**Why.** One mapping means one answer, and a field reaches the wire only because a view names it —
never because a domain struct grew one.
**Rejected.** Each surface keeping its own projection (the drift this replaces); sending domain
structs (every field of `chat.Meta` or `auth.Device` would become protocol); a view for write actions
(an action needs no view, and each surface names the few it calls).

## ADR-27 — The app's protocol types are generated from Go
*Realized in `tygo.yaml`, `mobile/src/app/core/protocol/generated/`; drift-checked in `ci.yml`.*

**Problem.** `nocturn-protocol.ts` was a thousand hand-written lines mirroring `serve`. A field added,
renamed or made optional in Go reached the app only when somebody remembered, and the shape tests
pinned the Go side alone.
**Decision.** Go is the one definition. `tygo` (pinned, `go install …@v0.2.21`, like the GSX
generator) writes `view.ts` and `serve.ts` from `internal/view` and `internal/serve`; they are
committed and CI fails on drift. A discriminant's literal (`'chat.token'`) and any narrower type are
`tstype` tags on the Go field; a set of values is a typed string with prefixed constants, which
becomes a TS union. The hand-written file keeps only what Go cannot say: the `ServerEvent` and
`ClientCommand` unions, and `DENY_OPTION`.
**Why.** The protocol is checked by the TypeScript compiler on every app build instead of by
attention; the convergence test still pins behaviour, the generator pins the shapes.
**Rejected.** A schema (JSON Schema, protobuf) as a third definition both sides derive from: more
machinery than one direction needs. A `go tool` directive: it would bring `x/tools` into `go.mod`
for a generator that never ships.

---

## ADR-28 — A secret store on demand: the model names a secret, a person lets a consumer use it *(accepted)*
*Its gate part (secrets as nodes of the permission tree) is in `.agents/docs/permissions-redesign.md`.*
*Built: the source interface (`internal/secret`, `Source`), the client (`internal/secret/bitwarden`,
tested against vaultwarden/server:1.37.3), its mirror into the tree and the http consumer
(`internal/workspace`, `secretnodes.go`; `secret.Place`; `egress.Request.As`), end to end against
Vaultwarden, and the ssh consumer (ADR-35). Sources are configured from the terminal
(`nocturn secret source`) or the app (the provider's built-in extension page, Extensions → Vaultwarden,
`secretsource.*` in `internal/serve`), both through `workspace.AddSecretSource`, several to a
workspace, each by its name. What a source is configured with is its provider's
(`internal/secret/provider`: one file per kind of store and a line in its registry, its settings and
its credentials declared as `internal/form` schemas, the credentials private-only; Bitwarden the
first), and the app draws the form from that declaration (`secretsource.providers`). A consumer (an MCP
server, an extension's credential) is given a secret by alias from the app's credential sheet
(`shared/secrets`, `app-credential`: a pasted value becomes a new `vault/<name>` for its host,
`secret.create`; or one of the secrets that may go there, `secret.list`, `secret.bind`,
`workspace.BindCredential`; `credentials.go`), refused when its host is not among the secret's
destinations.
Every value from a device (a source's credentials, a new secret, a plugin's key, an OAuth client
secret) is refused off a private connection: TLS, this machine, or a peer on the home network (a
private address), where it travels unencrypted, as the owner accepts; the daemon has no TLS. The
browser consumer is not. Research with sources: the Vaultwarden 1.37.3,
bitwarden/clients and sdk-internal code read for this ADR.*

**Problem.** Some work needs credentials nobody onboarded: configure the firewall, set up a host, log
in somewhere. They live in the household's password store (Vaultwarden). The model must be able to
have one used without ever holding its value, and "used" means different things: a key in an HTTP
header, a password or a passkey in a browser, a private key in an SSH handshake.
**Not this.** Onboarded credentials stay as they are: a skill or plugin brings its binding, the person
consents once when installing it, and the value rides every request to its host without asking. That
is the point of onboarding, and nothing here changes it.
**Decision.** Three parts, each with one job: the store gives typed material, the gate asks a person,
and a consumer puts the material to use inside the host. The model gets nothing but names.
- **The store.** Vaultwarden through the Bitwarden API, as a dedicated account that sees one
  organization collection and can only read. Its API key and master password live in nocturn's
  vault, and the keys derived from them are held in memory only. Material is typed as the store types
  it:
  - an API token, or a username with a password
  - a TOTP seed
  - an SSH key (Bitwarden item type 5)
  - a passkey (a login's FIDO2 credential)
  `secret_list` answers with aliases, types, sources and destinations, never values. The client is our
  own pure Go, stdlib plus `x/crypto`: EncString types 0, 2 and 4 and per-cipher keys, type 7 (COSE,
  written only for upgraded personal vaults) refused loudly. It is tested end to end against
  `vaultwarden/server:1.37.3` in CI, with an account, an organization and items the test registers.
- **Several stores, one namespace.** A workspace may mirror several collections, of one server or
  of several, each a source under a name the owner gives it (offered as the server's first host
  label and the collection, `vault-home`; `[a-z0-9-]`, at most 32, not `vault` or `ext`; unique).
  The name is its items' reference prefix and the key of its credentials in the vault, its aliases
  and its state; an add under a taken name is refused, a replace (same name, new settings and
  credentials) must name one that exists. An edit carries no credential and may go over any
  connection: a new name (its credentials, aliases, rules and the `--ref`s to its items follow; the
  files are written so a daemon never finds the source under a name without its aliases), the
  collection, the organisation, the sync. A new server is not an edit: the credentials were issued
  for the old one, so it is a replace with them. The items of all sources share `secret/<alias>`: an item
  gets its alias once, kept by source and item id, and never one another item holds. A name another
  source's item holds gets the source's name after it (`router-office`), one the same source holds
  `-2`. A gone item's rules are dropped before its alias is freed, and if they cannot be, the
  alias stays taken: a rule never passes to another item, of any source. Removing a source drops
  its nodes, rules and aliases, nothing of the others'. A source configured before sources had
  names is named `bitwarden` and keeps its aliases and rules as they are: nothing is migrated.
- **The consumers.** A consumer is a capability of the host that takes material and a destination and
  uses one on the other. Each enforces what its channel needs: the destination must match the item's
  URIs, or the item cannot be used at all.
  - **http** puts a token or Basic credentials into a header of `http_read` or `http_write`. The
    request's host must be among the item's URIs. The value never enters a URL or a body.
  - **browser** (with a browser tool, later) fills a login form, a TOTP code or signs a passkey
    assertion. The page's origin, or the passkey's RP ID, must be among the item's URIs: a password
    manager's rule against phishing.
  - **ssh** (`ssh_exec`, ADR-35) signs the handshake with the item's key. The host must be among
    the item's destinations (its `host` field: an SSH key item has no URIs), and its host key is
    trusted by a person on the first connection.
- **The gate.** No Kind of its own: a secret is a node of the permission tree
  (`.agents/docs/permissions-redesign.md`), its cells say which holders' calls may use it, and its
  destinations are exact hosts. The question names consumer, destination and secret together.
- **Providers.** Bitwarden is the first source behind a `Provider` interface (`Search` answers
  metadata, `Resolve` material); nocturn's own vault is another, 1Password and others may follow.
  A reference is `<source>:<item>`, the source by its name.
- **Echoes.** A value, once resolved, is known to the leak scanner for the life of the process, so a
  response that echoes it is redacted.
- **Remote agents (ADR-25)** have every secret off; only the owner sets a cell for one.
- **Scope now:** the store, the gate, the consumer interface, http and ssh. The browser comes with
  its tool and changes neither the store nor the gate.
**Rejected.**
- A tool that returns a secret's value, MCP or not: the approval would decide that it is read, not
  where it goes, and from the model's context it reaches the provider and any injected instruction.
- `bw serve` beside the daemon: it needs Node and serves the whole unlocked vault to whoever reaches it.
- Bitwarden Secrets Manager: Vaultwarden does not implement it (vaultwarden#3793).
- Porting the Terraform provider's Go client: it is MPL-2.0, so it is used as a reference only.
- A group per source (`secret/<source>/<alias>`): an Off on the group would close a whole store,
  but every alias the model and an `mcp.json` name would change, the one source there was included,
  and a source's name would compete with `vault` and `ext`. The model reads a flat alias plus the
  `source` field of `secret_list`; the owner sees the source on the node (`from`).
- A numeric suffix across sources (`router-2`): it says nothing about which store the item is in.
**Open.** Each is the stricter reading, built.
- *A remembered answer holds per holder and item*, for all of the item's destinations: they are
  exact hosts the item names, and a secret has no target patterns to remember one of them by.
- *An extension's own Allow on its credential is written when discovery first sees it* without a
  rule for that column, not only by an install command, so what was installed before keeps working
  (R4); a credential bound to a `*.domain` has no exact destination and cannot be used.
- *A connection's secret is never asked for* and is allowed only where the server's column says so:
  `AddMCPServer` writes it, a hand-written or catalog `mcp.json` gets nothing (a package could name
  any alias). The app's `mcp.add` and `secret.bind` write it, and a bind takes the former alias's
  Allow back.
- *A secret is given only to a consumer whose host is among its destinations*: refused when it is
  chosen, not warned about, and a credential's reference to such a secret is refused again at use,
  whoever wrote it (the CLI's `--ref` cannot check offline). A warning would let a password go to a
  host it was not made for, which is what a destination exists to prevent.
- *An item without an http(s) URI has no destination*, except an SSH key, whose destinations are its
  `host` field (ADR-35).
- *A declared credential without a value refuses its request*, an OAuth one nobody has signed in to
  included, and that is `needs auth`, not a failure. Letting the request out bare so the server's 401
  starts the sign-in would work as well, but it is the half-authenticated request the injector exists
  to prevent, and the sign-in does not need it: its discovery probes the server on its own.

## ADR-29 — Permissions are one tree
*Decided; realized in `internal/permtree` (the core), `internal/workspace` (`policy.go`,
`permissions.go`, `migrate.go`, `requests.go`) and `internal/extension` (`targets.go`, a foreign
tool's targets). The concept: `.agents/docs/permissions-redesign.md`.
Supersedes the policy and cage parts of ADR-4, ADR-25's `mcp-server.json` and the agent `autonomy:`.*

**Problem.** Six places decided what may happen — a Kind's rule per mode in code, one pool of
remembered answers for every surface (`grants.json`), an agent's `tools:` and `autonomy:`,
`mcp-server.json`, the voice cage, a credential's declaration — two of them invisible, and the pool
was a hole: an agent and a remote agent inherited what a chat had been allowed.
**Decision.** One tree per workspace is the only source of permission truth. Nodes are tools (and
later secrets); columns are holders set by the surface on the ctx, never by the model (a chat, a chat's
own timed column, an agent, a remote device, voice, an extension's own code); a cell is off, ask or
allow. Off means not offered, so the cage and the gate are one cell. Only Off and Ask are inherited,
and Allow on a tool with a target type covers no target (`*` is explicit). Defaults come from the
Kinds' specs; agents and remote devices have nothing by default, and an agent's `tools:` is a request
the owner accepts. An answer is remembered only for a chat: once nothing, "for a while" a timed Allow
in that chat, always an Allow in the chat column on the target or an offered widening; never for an
agent, a remote device, voice or an extension, and never on a locked node. `permissions.json` holds the
rules; one that cannot be read allows nothing. The gate stays policy-blind: agentkit gives a check the
calling tool (`agentkit.CallingTool`, `Action.Tool`) and the ctx, and the workspace's policy is the tree.
**Why.** R5 and R6 of the concept: one mechanism, and every rule that decides anything is visible
and editable in one place. Keeping answers per holder closes the shared pool by construction.
**Rejected.** Keeping `Select`, the voice cage or `mcp-server.json` beside the tree (two answers to one
question); gating MCP calls on the server's host besides the tool (the tool decides; its own host is
the operator's); refusing an agent.md with `autonomy:` outright (its meaning is carried into the
column, a diagnostic says so, and the agent keeps running); deriving the holder from the chat id
(the surface states it).
**Open.** Each is the stricter reading, built; the owner may loosen it.
- *A strict agent's migrated Ask cells are Off*, not Ask: it had nobody to ask, so it must not start
  asking. A guarded one keeps Ask.
- *A grant on a Kind migrates to the built-in tools of that Kind only.* An MCP server whose host was
  granted asks again per tool that the server does not mark read-only: `readOnlyHint` gives a tool
  Allow as the chat's default (only the chat's), every other MCP tool asks.
- *A foreign tool is decided per target only with a mapping* (`plugin.json`, the extension's
  `manifest.json`, the owner's `mcp.json`). A mapping nocturn reads off a tool's schema is a proposal
  and is not applied, so a tool nobody mapped stays a node without targets; a mapped argument that
  cannot be read refuses the call.
- *`mcp-server.json` reaches only devices of class `agent` paired when the daemon first opens the
  workspace*, and app devices, which could call `/mcp` before, have nothing. A remote device paired
  later has nothing until the owner gives it tools: `nocturn remote allow <device> <tool>...` (closed;
  `nocturn perms set remote:<device> ...` for single cells, `remote show` and `perms show` to read).
- *An agent's request is for built-in tools only*, as its cage was; plugin and MCP tools for an agent
  are set in the tree by the owner.
- *A plugin's own column is computed from its manifest's `uses`* (default, Allow on every target)
  rather than written at install, and it must pass together with the calling holder's column, so a
  plugin never widens a chat. Rules written at install come with secrets (step 6).
- *A default Off on a node beats an Ask the owner sets above a target* (permtree open point 3), so
  agents and remote devices have no default rows on tools with a target type at all, which reads as
  Off.
- *A sub-agent called from a chat runs as the agent*, in its own column, asking out of band; it never
  sees the chat's answers.
- *Editing from the terminal writes the file* (`agent accept`, `perms set|clear`, `remote allow`); a
  running daemon reads it at its next reload (`nocturn reload`, or `--reload` on the command), not on
  its own: there is no watcher on `permissions.json`. Offline the commands place only the built-in
  and sub-agent tools; plugin and MCP rules show as stored until a daemon has them. The
  notice of a pending request is sent once per change of what is pending, per daemon run.
**Detail:** `.agents/docs/permissions.md`, `go doc ./internal/permtree`.

## ADR-30 — Images are kept by content beside the chats; a model is a named preset
*Realized in `internal/attachment`, `internal/models`, `agentkit` (`Message.Images`, `WithMedia`,
`ModelFrom`); served by `internal/serve` (`/attachments`, `model.list`, `chat.configure`).*

**Problem.** A person wants to show the assistant a photo and pick how hard it thinks, per chat. The
bytes must not bloat transcripts or ride the WebSocket, a text model must not silently answer about a
picture it never saw, and provider model ids churn.
**Decision.** An image is uploaded over HTTP (`POST /attachments/{ws}`, 10 MiB and 4 per message by
default, `NOCTURN_ATTACHMENT_*`) with the device bearer in the Authorization header only — never
`?token=`, which would leave it in logs, proxies, history and Referer; the app fetches one (`GET
/attachments/{ws}/{ref}`) with the header and shows it as a blob URL. It is sniffed by its bytes
(JPEG, PNG, WebP; HEIC refused by name), and kept once per workspace under its SHA-256 in
`attachments/`, outside the mount, opened through an `os.Root`. A transcript holds `{mime, ref}`
only; agentkit loads the bytes per turn through the consumer's loader, all of the turn's own and the
newest `historyImages` before them, and leaves an `ImageNote` for the rest. A chat's model is a
preset the owner names in `models.json` (Quick, Standard, Deep → provider id, `images`, `effort`);
the chat keeps the preset's name and an effort in its meta, a submit may override both for one turn,
an agent names them in frontmatter. One `Router` LLM hands each turn to its preset's client; each
adapter renders images and effort its own way (OpenAI content parts and `reasoning_effort`, Gemini
inline data and a thinking budget). Deleting a chat releases the images no other chat holds; what
was never sent is swept after an hour.
**Why.** References keep transcripts small and the leak scanner's domain unchanged: a person's own
picture to the model provider is not a tool's egress. Content addressing makes the same photo one
file and makes a ref unforgeable into a path. A preset is a word that survives the provider renaming
its ids, and stating what it takes is the only way to refuse instead of guess.
**Rejected.** Images inline in the transcript (megabytes resent and rewritten on every save); base64
over the WebSocket (every frame's limit raised for the odd photo); converting HEIC (no pure-Go
decoder; the app converts); a model list hard-coded in the binary; inferring vision support from the
model id.

## ADR-31 — A voice note goes to a model that hears it as its recording, to any other as its transcript
*Realized in `internal/attachment` (recordings), `agentkit` (`Message.Audio`, `Said`, `Heard`,
`NoAudio`, the recordings' share of `WithMedia`), `agentkit/openai` (`WithAudio`, `Transcriber`),
`agentkit/gemini` (inline audio, `Transcriber`), `internal/models` (`Preset.Audio`), `internal/serve`
(`Transcriber`, `voiceNotes`, `chat.submit`'s `audio`, `model.list`); the app's composer and message
view.*

**Problem.** A person wants to talk to the assistant the way they send a voice message — hold, speak,
let go — rather than type, and to see and replay what they said. Some models hear audio, most do
not, and which do is the owner's to say, as it is for images.
**Decision.** The app records a voice note as 16 kHz mono PCM16 WAV on every platform, from the
microphone path the live session already has; two minutes are 3.8 MB. It is uploaded like an image
(`POST /attachments/{ws}`), sniffed by its bytes (WAV, and WebM or Ogg with Opus, MP4 or ADTS with AAC
for other clients; an MP4 or WebM with a video track refused), kept by SHA-256 beside the images with
a limit of its own (`NOCTURN_AUDIO_MAX_BYTES`, 8 MiB), released and swept by the same rules.
`chat.submit` names the recording (`audio: {ref, durationMs}`) and no text, and the user message keeps
`{mime, ref, durationMs}` (`Message.Audio`). Where it goes depends on the chat's preset:
- **A preset with `audio: true` hears it.** The recording is the message: its content is empty
  (or a transcript, if one was made at upload), the bytes are loaded per turn like images — the
  turn's own and the newest `historyImages` earlier ones, counted apart — and sent as an
  `input_audio` part (OpenAI-compatible) or inline data (Gemini); older ones, and any recording a
  model that hears none is shown, stand as their transcript or `[voice note, 0:12]`. Nothing is sent
  to a transcriber.
- **Any other preset gets it written down.** The app uploads with `?transcribe=1`; before the upload
  is answered the daemon has it transcribed through a `Transcriber` port, with an instruction to write
  the words down verbatim in the language spoken, and answers with the transcript, kept for the
  submit for an hour and made again when lost. The words are the message's content. Who transcribes,
  and so where the recording goes, is the owner's setting (`NOCTURN_TRANSCRIBE`): the chat endpoint
  (`OPENAI_BASE_URL`, a chat completion with an `input_audio` part) with an audio-input model named
  in `NOCTURN_TRANSCRIBE_MODEL`, or Gemini's `generateContent` with `GEMINI_API_KEY`
  (`gemini-3.5-flash` by default), or nobody. Unset, a model named for the endpoint chooses it, else
  a Gemini key chooses Gemini, else nobody.
- **Neither:** a submit is refused, and the app hides the microphone for that preset. `model.list`
  says per preset whether it hears audio and, as `voiceNotes.by`, who writes notes down; the app
  decides per chosen model, and follows the model chip. With no preset that hears and no
  transcriber, a recording is refused before a byte is kept.

The app shows the player, and the words under it when there are any. Surfaces with no player (the
chat list, the terminal, a chat's name) show a message's `Said()`: its words, or
`[voice note, 0:12]`. Live voice and the satellites are unchanged.
**Why.** A model that hears the voice hears more than its words — tone, hesitation, the language —
and needs no second service; the owner already says per preset what it takes, so audio is one more
of those words, and it travels as images do (by reference, loaded per turn, a note where it is not
sent). For every other model one transcription makes the voice note a text message to everything
after it: any preset answers it, the leak scanner, memory, search, the terminal and a retry read
words, and the transcript is what the person sees they said. Transcribing only on request keeps the
voice of a chat on an omni model away from a second provider. An empty content rather than a
placeholder keeps one rule for renderers — the player, then the words if any — while `Said()` gives
the surfaces without a player one text for both kinds. Both transcribers sit behind one port because
what an owner already pays for differs. WAV because every model and transcriber takes it and every
WebView plays it, which neither WKWebView's MP4 nor Chrome's WebM is. A recording leaving for a
transcriber or a model is an outbound destination of its own, and it is the person's voice: it is
named where it is decided (the startup log says where recordings are written down, `voiceNotes.by`
and the presets name it to the app, the app's voice settings show both), and it is one word to stop.
It is not a gated tool's egress — the person sent it, as they send a picture to the model provider —
so the permission tree does not ask about it. A transcript is the daemon's, never the client's: a
submit names a ref, so no device can put words in a voice note that the recording does not hold.
**Rejected.** Always transcribing (a second provider hears every voice note, and a model that hears
audio is handed less than it could take); never transcribing (most models hear no audio, and the
person would never see what was understood); a placeholder content such as "(voice note)" (every
renderer would have to hide it again); transcribing on the phone (the WebView's speech recognition
exists on few platforms and differs on each — the dictate key it fed is gone); the client's
transcript in `chat.submit` (anyone holding a bearer could send words the recording never said);
keeping the recording only until transcribed (a voice note is replayed, as in any messenger);
compressed recordings from the platform's MediaRecorder (MP4 on iOS, WebM elsewhere, and Gemini lists
neither as audio it takes).

## ADR-32 — Work items: typed content with an optional workflow, and a parked call is a draft item
*Realized in `internal/work` (items, collections, the type registry, the block registry `blocks.go` with
a file per block, `block_<name>.go`, the timers, the revisions, the tools),
`internal/workspace` (`work.go`: the tools' host side, parking, answering, the mini-chat; `asking.go`),
`internal/agent` (`park:`), `internal/attachment` (PDF), `internal/view` (`work.go`, the `work` and
`remind` inbox sources; `work_revision.go`), `internal/serve` (`work.*`); the app's Work destination
(`features/work`: `app-work-blocks`, the blocks in `blocks/` with `WORK_BLOCKS`) and an item's
History. Replaces
`internal/reminders` and `reminder.*`.*

**Problem.** The owner's morning: "go through my mails and draft replies". Today an unattended agent's
Ask waits in the broker's memory for two minutes and is then refused, so a scheduled agent that wants
to send a mail either sends nothing or needs Allow — and the owner wants to read, edit, have it
redone ("shorter") or refuse each reply, at breakfast, not within two minutes of 6 am. Beside that the
household keeps things that are not to-dos — a recipe the assistant found, a shopping list, the
dentist's letter — and a reminder was a store of its own that knew nothing of either.
**Decision.** One durable store of work items per workspace (`work.json` beside `inbox.json`,
versioned, atomic, fail closed: a file that cannot be read is not written over).
- **An item is typed content plus an optional workflow.** Content: a type from a registry, its data
  checked against the type's schema (`agentkit.Schema`; an error names the place, "data/ingredients/
  0/text: want a string", so the model can fix its call), a title, a markdown body, a place,
  attachments by ref. Workflow, where the type has one: a status (open, in-progress, waiting on the
  owner, done, dropped, with a history), an assignee (the owner or `agent:<name>`). Any item may have a
  time (`remindAt`): **a reminder is an item with a time**; it pops (push, inbox, in-app) and stays
  until done or dropped; a new time is a snooze.
- **Types are data, rendered from a layout.** A type is a schema and a layout of generic blocks
  (images, facts, checklist, steps, markdown, links, place, attachments, call); the app renders any
  type from its layout and has no code per type. Built in: note, task, question, draft, recipe. The
  registry is an interface (`work.Types`) fed by the built-ins; a plugin declaring types later is a
  second source joined in, not a change to the store or the app. One block action exists: a
  checklist's `addTo` makes its ticked entries tasks of a collection (a recipe's ingredients on the
  shopping list), made when missing, the ticks cleared so a second press adds nothing twice.
- **The blocks are a registry on each side (ADR-37's rule).** On the daemon a kind of block is a
  `work.BlockKind`: its name, how it checks a layout entry (its path, facts, actions, label, and that
  the type's schema shapes the data there as it reads it), how it checks an item's data at its paths
  (a part of `Validate`), and which content fields it shows with what label (what `FieldLabel` and
  an item's history read); in the app it is a component behind one input contract (the item, its
  type, the layout entry, the workspace, and what it may emit: a tick, an action, a call edit) and a
  `WorkBlockKind` in `WORK_BLOCKS` (whether it has something to show, whether its label heads it).
  **A new block is one file per side and a line in each registry** (`block_<name>.go` and
  `blockKinds`; `features/work/blocks/<name>-block.ts` and `WORK_BLOCKS`); nothing else names a kind,
  and the wire carries only its name. A layout naming a block the daemon has none of is refused
  where the type is declared (`CheckLayout`); a kind the app has none of draws nothing (one quiet
  line in a development build), so an older app shows a newer type without the new block. A type a
  plugin or the owner declares uses only the registered blocks: a block draws in the app, so it is
  app code, never data.
- **Collections** are named boxes ("Recipes", "Shopping list") with a default type and a view (list
  or cards); an item lives in at most one. The model lists them freely; `collection_create` asks
  (its own Kind, `collection`, Ask attended and unattended, off for voice): a new box in the owner's
  work is theirs to agree to.
- **A parked call IS a draft item.** When a holder parks, the workspace's approver (`asked`) does not
  ask the broker: it keeps the call — tool, the model's arguments, the gate's Kind and target, the
  holder, the run, the tool's input schema — as a `draft` item waiting on the owner, and the gate
  returns a `work.Parked` refusal that the result filter turns into a note ("Not done yet: the owner
  reviews this call first …"). The broker never holds it and no ended approval is kept, so the
  inbox's approval sources and the work source never show the same thing twice. Who parks: an agent
  run of that agent (a sub-agent inside a chat waits as before) whose declaration parks — `park:` in
  its frontmatter, by default **on for a scheduled agent and off for a manual one**; chats never park.
  A draft nobody answers is dropped after `parkFor` (workspace.json, 7 days), by its timer or by an
  answer that comes too late (after downtime, before the timer fired), and its run is told so, as
  for a refused one. A draft whose answer was under way when nocturn stopped (claimed, its outcome
  never written) is dropped on the next open as interrupted, never put back to wait, since an
  approved call may have run and a draft is answered once; its run is told what is known.
- **Answering a draft** (`work.answer`, once — the first answer claims it; from a device that may
  approve, for every answer, since a rejection or a send-back ends the ask as surely as an approval
  does, ADR-18): *approve* runs the call as
  drafted; *approve edited* runs the owner's arguments; both run as the holder, in its run, under the
  **live** tree, with the owner's answer standing in for exactly the questions the draft showed them:
  each a Kind and a target (the ask that parked it, and every target its arguments reach, read as the
  gate reads them; for edited arguments, the targets those reach). Nothing is remembered and a lock
  changes nothing, as an agent's answers are never remembered anyway. Any other ask the call makes
  while it runs — a redirect to a new host, a secret's use the draft did not name — parks it again
  as a new draft that shows the questions answered so far beside the new one and replaces the old;
  a confirmation (a host's key, `kinds.Spec.Confirms`) is never answered by a draft and is asked
  live. Off, an edited target under Off, or a tool no longer offered refuses and the draft is
  dropped with why.
  *Send back* runs nothing and tells the run "The owner did not send this. They ask: …"; the draft it
  writes instead is linked both ways (`replaces`, `replacedBy`). *Reject* tells it "Refused by the
  owner: …". The run is told as **the next message in it**, from the host's words, and goes on; the
  words are that message's context, which nobody said, and a surface shows "Draft · approved" (sent
  back, refused) in their place. A run's task and a wake's note are context the same way: a run's
  first message stands as what started it ("Started · by you", "Started · schedule 07:00"), a wake
  as "Woken · 07:00".
- **The mini-chat is one mechanism with send-back.** An item's page has its conversation inline:
  to a waiting draft a message is the send-back; to any other item it goes to the item's own
  conversation, made on the first message — the assigned agent's run, or a chat of the owner's whose
  first message carries the item (title, time, place, body, data, its images within the per-message
  limit) as context. The context is the message's own field (`agentkit.Message.Context`), never glued
  into the owner's words: the model reads it before them, a surface shows "About · <title>" in its
  place, and what the owner wrote stays what they wrote.
- **Items stand on their own.** `work_create`'s description, its parameters and one block of the
  system prompt say what an item must carry (a self-contained title; who, what, where, when; the
  question or decision; names, numbers, ids, links; the attachments by ref). The link back to the
  conversation, and how far into it the item was made, is set host-side from the turn, never by the
  model; an attachment must be an image or recording a message of this conversation carries and is
  kept, else the call fails naming the ref. An agent sees and changes only the items assigned to it
  or made by it; a draft is never changed by a tool.
- **Attachments are refs into the one store** (ADR-30/31), which now keeps PDF documents too, with a
  limit of their own (`NOCTURN_FILE_MAX_BYTES`, 16 MiB; 0 keeps none). A file is held while a chat,
  an item or a kept revision of one holds it, so a release or a sweep never takes what an item, or
  an earlier version of it, still shows; revisions that cannot be read hold everything.
- **What an item says is kept in revisions.** Its content — title, type, data, body, collection,
  place, time, attachments — is snapshotted whenever `Store.Update`, the one write path, changes it
  (data compared as JSON, field by field): a number, when, the holder of the change, the note of the
  history line it added, the fields it changed. The workflow — status, assignee, a parked call, the
  conversations it links to — is no part of one, so a status change writes none. The item as made is
  revision 1, written when its content first changes. Each item keeps its last 50, in a file of its
  own beside `work.json` (`work-revisions/<id>.jsonl`, one revision a line, rewritten atomically when
  that item's content changes). **A rollback is a new revision**: `Restore` writes the old content as
  the newest, noted "restored rev N", workflow untouched; nothing is deleted or rewritten, so what a
  restore replaced can be restored in turn. A collection gone since is not brought back; a parked
  call is answered, never restored. The owner restores from an item's History in the app; the model
  reads revisions with `work_history` (decided by its name, as `work_list`) and restores with
  `work_restore`, its own Kind `work.restore`: Ask attended and unattended, off for voice. A surface
  gets each revision laid out as the item by its type, its changed fields old beside new as text,
  labelled from the type's layout — no code per type.
- **Reminders migrate in once**: `reminders.json` becomes open tasks with their time, the file kept as
  `.migrated`. `remind` and `remind_list` stay as thin aliases over items, because the signed catalog
  skills name them and re-signing them is the publisher's key; `remind_cancel` and `reminder.*` go.
**Why.** The waystation is what was missing between "allow" and "ask now": the owner decides about a
concrete call when they have time, with the call in front of them and editable, and the agent does
not stand still meanwhile. One store for drafts, questions, reminders and kept things is one list, one
inbox source and one mini-chat instead of four of each. Parking in the approver keeps the gate
policy-blind (ADR-11) and the tree the only thing that decides (ADR-29): parking changes *when* the
owner answers, never *what* may happen. A draft's title is the gate's tool and target, not the
model's words, as an approval's is (ADR-4); the arguments are shown as data, in an editor generated
from the tool's schema, which alone says what a field is (an address is a string of `format: "email"`,
never a parameter called `to`; a body of `format: "markdown"` is rich text, ADR-42), so the editor
knows no tool. Revisions live apart from the items because `work.json` is written whole on
every change of any item (a status, a reminder popping, a read mark) and read whole at start: fifty
snapshots of every item in it would multiply each of those writes for a history read only when
someone opens it, while a file per item is written only when that item's content changes. The cap is
per item, so a busy shopping list cannot push a recipe's history out. A snapshot rather than a diff
keeps every kept revision restorable on its own after the oldest are dropped. Writing a change runs
free because the version before it is kept; putting an old version back can undo the owner's own
edit, so the model asks for it.
**Rejected.**
- *Ending the run at the ask and resuming it with the call's result appended*, the shape first
  agreed. Every provider needs each tool call answered before the next message, so a run left with an
  unanswered call cannot take any other message — the owner's, a wake, a restart's — and a morning
  agent would draft one reply per answer instead of all of them. The parked call is answered at once
  with the note; the owner's answer is the next message. It needs no change to agentkit's loop.
- *A queue of parked approvals beside the broker*: two systems that show the same ask.
- *Per-type code in the app* (a recipe component): every new type would be an app release; a layout
  of generic blocks is data a plugin can ship.
- *A fixed list of block kinds* (a const list on the daemon, one switch over them in the app): every
  new block (a parcel's status timeline, a mail thread) would edit shared code in both places.
- *Parking chats*: the owner is in front of a chat; an ask there waits as before.
- *Revisions inside `work.json`*, beside the item: see Why. *A rollback that rewinds* (drops the
  revisions after the one restored): the version it drops would be lost, which is what revisions
  exist to prevent.
**Open.** Each is the stricter reading, built.
- *The owner's approval covers the questions its draft showed, of the approved tool's own call
  only*; a script (`code_run`) that calls other tools asks for those as its holder would, parking
  them again, and a call with an ask the draft could not foresee (a redirect, a secret's use) takes
  a second draft.
- *Types come from the built-ins only*; plugin-declared types (schema and layout in `plugin.json`) are
  the next round, behind the same `work.Types`.
- *A document is kept and shown but not sent to a model*; the mini-chat names it in the item's
  context.
- *An agent attaches only what its conversation carries*; a file it fetched reaches the store only
  through a tool that puts it there, which does not exist yet.
**Detail:** `go doc ./internal/work`, `.agents/docs/architecture.md`, `.agents/docs/permissions.md`.

## ADR-33 — The assistant shows a chart, a table, a diagram or a page as a block a call put into the transcript
*Realized in `agentkit` (`Block`, `Show`, `ToolEnd.Blocks`, `PromptNoter`), `internal/show` (the four
tools, `Limits`, the block id, the prompt note), `internal/workspace` (`composePrompt`),
`internal/chat` (`ToolNode.Blocks`), `internal/view` (`Block`), `internal/serve` (`chat.tool`'s
`blocks`), `internal/tui` (a named line), the app's `shared/blocks/` (a renderer per kind,
`registry.ts`, `versions.ts`, `readout.ts`, `pan-zoom.ts`, `ask.ts`, `chart-spec.ts`, `page-runs.ts`),
`shared/sandbox/` (the sandboxed frame, its guard and fonts) and `src/index.html`'s `frame-src 'none'`.*

**Problem.** An answer is text. Numbers over time, a list of records, a process or a small working
tool read badly as text, and a model that writes Markdown tables and ASCII charts is spending the
person's attention on layout. What the model shows must survive a reload and appear on every device,
and it is model output: a prompt injection writes it as easily as a sentence.
**Decision.** Four tools put a block into the transcript instead of text into the model's context:
`show_chart` (a Vega-Lite spec, data inline), `show_table` (columns and rows, or CSV), `show_diagram`
(Mermaid source), `show_html` (a self-contained page). Each validates what the model wrote and hands
the block to `agentkit.Show`; the model reads one line (`Shown to the person as block k3f9qa: chart
"Rain" (1.2 KB). It is on their screen: do not repeat its data or source as text; …`) or what to fix
(`spec.layer[0].data.url: data must be inline`). A block is `{id, kind, title, body, replaces}`; its
kind is a plain string on the wire.
- **Told once, in the prompt.** A tool may bring a note for the system prompt (`agentkit.PromptNoter`;
  a family returns one note, `ToolSet.PromptNotes` says it once), and `composePrompt` adds the notes
  of exactly the tools a runner is offered, at most 2 KB together. The show tools' note: visual
  output goes only through them, never as SVG, HTML, Vega-Lite or Mermaid source in the answer, and a
  change is a new version with `replaces`. A chat has it, an agent once its request is accepted, a
  spoken session never; no show text is written in the prompt code.
- **Versions.** A block's `id` is six random base32 characters the show tool gives it, named in the
  confirmation, which is how the model, which sees its own results, refers to it. Every show tool
  takes an optional `replaces: <id>`: asked to change a block ("make it a bar chart", "only the last
  30 days"), the model shows the whole new version naming the old one, of any kind. Nothing is edited
  and nothing is rewritten: the transcript stays append-only, both versions are kept on their calls,
  and the app groups them (`blockVersions`, by id, generic over kinds): one box where the newest
  stands, with a quiet `V2 OF 2 ‹ ›` under it to step back, and each earlier version, where it was,
  one line, "Replaced by v2 below", that scrolls to that box. The box's MORE menu starts with "Ask to
  change…", which puts `Change <title>: ` into the composer (where a page provides one, `BLOCK_ASK`);
  most people just type. The terminal names a block's id and puts `replaces <id>` on a line of its
  own.
- **A kind is open, not a case.** On the daemon each kind is a file of `internal/show` (its tool, its
  checks, its name and kind constants) and a line in `registry` (`show.go`), and the permission tree
  takes the names from `show.Names()`. In the app each kind is a renderer component that takes the
  block's body, a name, full screen and compact through four inputs and nothing else
  (`BlockRenderer`: draws, says itself when it cannot, offers what it saves as), and a line in
  `BLOCK_KINDS`, the one registry a widget's views are kinds of too (ADR-40). Nothing
  between them names a kind: agentkit, the forest, `view`, the wire, the fold (`chat-model.ts`),
  the turn's layout, the shell `app-block` and the terminal carry a block whatever it is, and a kind
  the app has no renderer for is a box saying so. A new kind is one tool file and a registry line on
  the daemon, one renderer and a registry line in the app, and a page for the tool in the docs.
- **Where it lives.** On the call that showed it: `ToolSet.Call` collects a call's blocks and puts
  them on its `ToolEnd` (a failed call shows nothing), `chat` keeps them on the call's node of the
  turn's tool forest, `view` and `chat.tool` carry them, and the app draws them where the call sits
  in the answer. A call that did nothing but show has no log line: the box is its record.
- **Limits** are settings: `NOCTURN_SHOW_MAX_BYTES` (256 KB a block) and `NOCTURN_SHOW_MAX_ROWS`
  (500); a table has at most 40 columns, a diagram 50 000 characters (Mermaid's own ceiling). Zero
  limits offer no show tools at all. What a chart may make of its data is fixed, not a setting,
  because Vega runs on the app's own thread: generated data (`sequence`, `sphere`, `graticule`), an
  impute's generated keys and `sequence()` or `pad()` in an expression are refused; bins, ticks and
  density or quantile points are at most 1000; and the rows a view's transforms may come to,
  counted at their most (`flatten` by the longest array in the data, `fold` by its fields,
  `density` and `quantile` by their points, `impute` by the cross product), at most 100 000. The
  daemon (`chartspec.go`) and the app (`chart-spec.ts`) check alike, from one list of cases
  (`internal/show/testdata/chart-bounds.json`).
- **Permissions.** Normal built-in tools decided by their names: allowed in a chat (they change
  nothing outside the transcript), off for an agent until its request is accepted (then allowed, as
  every tool decided by its name), off for voice and remote devices, which keep no transcript a block
  could stand in.
- **Drawing, as untrusted output.** A chart is drawn by Vega in the app: the model's config,
  background, padding and size are replaced, every load goes through a loader that refuses, any
  `url` or `href` is refused (by the daemon and again by the app), and expressions run in Vega's
  interpreter, not compiled into functions. A diagram is drawn by Mermaid at `securityLevel:
  'strict'` and shown as an `<img>` of its SVG, where nothing runs or loads; a `%%{…}%%` directive
  anywhere in the source is refused by the daemon, and Mermaid's `secure` list holds the theme's
  keys beside its own, so one that reaches the app cannot restyle it. A table is text. A page
  is drawn first as its markup alone, in a frame with no sandbox token, so none of its scripts run:
  a script runs on the app's own thread, and a `for(;;){}` would freeze the app at every opening of
  its chat. A tap on Run starts it, and the app remembers that page (by its text, `PageRuns`) as
  started until it is closed. Started, it runs in an `<iframe srcdoc>` with `sandbox="allow-scripts"`
  and nothing else (an opaque origin: no app DOM, storage, bearer or daemon; no forms, popups,
  dialogs, downloads, top navigation), under a policy put in front of the page (`default-src
  'none'`, inline script and style only, `img-src data: blob:`, fonts only as `data:`, which is how
  it is handed the app's IBM Plex), with a guard script that runs first, and the app's own
  `frame-src 'none'` stopping the frame from navigating itself. The guard takes the WebRTC
  constructors away, unwritable; makes shadow roots impossible (`attachShadow`, `setHTMLUnsafe`,
  `setHTML`, `Document.parseHTMLUnsafe`, `Document.parseHTML` and `document.open`, `write`,
  `writeln` throw and cannot be put back, and the page's markup has every `shadowroot…` attribute
  renamed before it goes into the frame), so the document is one tree; and on every change to it
  removes every frame, object or embed in the whole document, with functions it took before the
  page ran, before the frame's document commits (a task later). That frame is one shared part
  (`n-sandbox-frame`, taking the page, a name and whether its scripts run), so a widget's own view
  can use it as it is. It reports only its height, by postMessage from its own window, clamped
  (120–560 px inline, the screen in full screen; 240 px while it does not run). Nothing in any block
  opens on its own.
- **The look** (style A): a hairline box in the answer's column, its title whole on a line of its
  own, under it a cap line `KIND` with SOURCE (what the model wrote, as text), MORE (asking for a
  change, then PNG/SVG for a chart, CSV for a table, SVG for a diagram, .html for a page, and
  copying the source) and FULL. Inside something with chrome of its own (a detail sheet) a block
  is bare (`chrome="none"`): the drawing and its readout, full screen on a held finger; on Home's
  front panel it is a cell (`chrome="compact"`, ADR-40). A block is
  drawn again whenever the page's colours change (`ThemeService.palette`), whatever changed them. Charts are ink: one series in `text`, several
  in the steps to `text-faint`, because colour means state in this app. Vega (with vega-lite and
  vega-interpreter) and Mermaid are `import()`ed the first time a block of their kind is drawn; the
  initial bundle is unchanged.
- **Reading a chart.** A chart is read where it is pointed at, in the app's own readout (`readout.ts`,
  drawn by `chart-view.ts`): a hairline rule in `text-faint` at the data's x nearest to the pointer
  (snapped to the x values the data has; bars side by side are one column), a small square on each
  series there, and beside the rule a box on `surface` in a `rule-strong` outline, no shadow, with
  the x on top and a line per series (its colour, its name in capitals, its value in Mono). The box
  stays inside the chart, on the rule's right, on its left near the right edge. Bars of categories
  laid along y are read along y by a horizontal rule; where an x means nothing (a pie, a heatmap,
  views side by side or faceted) the nearest mark's own tooltip fields are the readout. A mouse or a
  pen reads by hovering (`(hover: hover) and (pointer: fine)` only) and leaving the chart takes it
  away; a click does nothing more. A finger scrubs: drawn sideways along the chart it reads under
  the finger (`touch-action: pan-y`, so up or down still scrolls the chat), and the readout goes a
  moment after it lifts; a tap reads at its x until a tap elsewhere. A focused chart steps over the
  x values with Left and Right (Up and Down where it is read along y), Home and End, and lets go on
  Escape; what a key reads is said to a screen reader. A moving press is no hold, so a scrub never
  opens the full screen or a cell's menu, and on Home a chart's cell does not open its drill-in on a
  tap (the drill-in stays a key under it, `BlockKind.pointer`). In a cell the readout writes fewer
  decimals and a short x (`14:00`, `Mon 30`); under reduced motion it neither fades in nor out.
  What is read is Vega's own scenegraph and scales, never the DOM: every item carries a tooltip,
  the spec's own or one made from its encoded fields (`mark.tooltip: {content: "encoding"}` in the
  app's config), whose fields name the series and give its value; the x of a time axis comes from
  the scale (Vega-Lite's default tooltip date drops the hour), and nothing is compiled or fetched
  for it. Vega's own tooltip hovers by title attribute, so it is off. A series' colour reaches a
  style only as a plain colour, never a `url(…)` a spec sets.
- **Pan and zoom.** Full screen, a single view or layer with a quantitative or temporal axis is
  bound to an interval param on its scales: one finger (or the mouse) pans, the wheel zooms, a
  double tap resets, and two fingers zoom because their spread is handed to Vega-Lite as wheel
  events (it zooms on the wheel alone) and their moves are kept from its pan; the chart is read the
  same way meanwhile, a point panned or zoomed out of view read but not marked. A diagram in full
  screen fills the screen and pans and zooms by a CSS transform of its image.
- **The terminal** names a block on a line under its call (`▦ chart · Rain  k3f9qa  shown in the
  app`, then `replaces 7xm2qa` for a new version) and shows its source in the call's detail.
**Why.** A block is a call's output for the person, so it belongs to the call, not to the model's
conversation: the transcript is what is sent to the model again, and a block there would be re-sent
or need every adapter to skip a field, while the forest already holds every call where it ran,
nested ones included (a script's or a sub-agent's show), and is what the app and the terminal draw
calls from. Vega-Lite and Mermaid are what models write best, and declarative specs drawn by the
app's own libraries cannot do what a model's script could. The page is the one block that runs the
model's code, and the measurement decided its fence: in Chrome and WebKit, a sandboxed srcdoc frame
under `default-src 'none'` still sent STUN packets to any host through `RTCPeerConnection` (a CSP
has no say over WebRTC, and `webrtc 'block'` is not implemented), did so again from a frame nested
in it (srcdoc is not stopped by `frame-src`), prefetched a `<link rel=prefetch>`, and navigated
itself to any URL by `location`, a meta refresh or a link. The frame's own `frame-src 'none'` and
`child-src 'none'` stop a frame with a URL, never one made from `srcdoc` or left at about:blank (in
Chrome 158 and WebKit alike); a nested about:blank is cross-origin to its sandboxed parent in both,
so a page cannot reach into one by script, but a srcdoc child runs scripts of its own. A shadow root
was the guard's blind spot: 33 escapes probed (an `RTCPeerConnection` built in a nested window, and
STUN datagrams counted at a listener), the first guard let 11 out in each engine (seven through a
shadow root: `attachShadow`, declarative in markup, `setHTMLUnsafe`, `parseHTMLUnsafe`,
`document.write`; four by replacing what the guard called, `Element.prototype.remove`,
`querySelectorAll`, a `MutationRecord` getter, or by a prefixed name, `x:iframe`); with the guard as
it is, and the app's `frame-src 'none'`, none got a byte out in either engine.
**Rejected.** Editing a block in place or a patch to one (the transcript is append-only, and a
model rewrites a whole spec more reliably than it patches one); a version store of the daemon's (the
calls already keep every version, and grouping is a view); revisions as a kind's feature (every
kind would grow its own); show text in the prompt code (a family's note comes with its tools); Blocks as a part of `agentkit.Message` (re-sent to the model, and blind to nested
calls); rendering model HTML or Mermaid's SVG in the app's DOM (one sanitizer bug from the bearer);
`allow-same-origin` (the page would be the app); vega-embed (its action menu and link handling are
what is not wanted, and it is more to load); a palette of hues for charts (the design gives colour to
state alone); a remote `data.url` fetched by the daemon (an egress path past the gate).
**Open.** Each is the stricter reading, built.
- *`replaces` is checked by its shape, not against the chat.* A show tool sees no chat; an id the
  chat does not hold makes a block of its own, drawn as any other.
- *Pinch is a wheel.* Vega-Lite has no pinch; two fingers move by wheel events and the first finger
  still pans a little while they do.
- *A block is not leak-scanned.* It goes to the person's screen and file, never out of the house,
  and holds only what the model wrote, which never held a secret's value.
- *SAVE downloads through the browser.* In the iOS app that needs the share sheet
  (`@capacitor/share`), not wired; copying works everywhere.
- *The page guard is code, not a browser boundary.* It stops what was probed; a browser API that
  reaches the network outside CSP and is not in its list would pass it. A page that uses web
  components of its own does not work: there is no shadow root.
- *A started page is the person's to stop.* Run is remembered for the session; one that hangs
  hangs the app until it is closed, and is a preview again after.
- *A chart's cost is bounded by its rows, not its drawing.* A regular expression that backtracks,
  or a dash pattern a thousand times finer than a pixel, is not refused.
- *Next candidates* (not built): **files** — a document, an export or a generated image the person
  downloads, kept by content like an attachment (`show_file`, ref only in the forest); **maps** — a
  GeoJSON block drawn on tiles the app serves itself, since tiles from a provider are an egress;
  **code-run results** — `code_run`'s output and a chart of what it computed, as one block rather
  than a log line; **timers and countdowns** — a live block that ticks on the device (a reminder's
  remaining time, a running agent's progress) from data the daemon updates; **forms** — a few fields
  the person fills in and sends back as the next message, the answer typed by the app, not the page;
  **choices** — buttons that submit one of the model's options as the person's message; **math** —
  KaTeX for formulas (Mermaid already brings it); **diffs** — a before/after of a file the model
  wants to write, beside the approval that asks for it.

## ADR-34 — A picture the assistant makes is a tool's, asked for, kept like one a person sent
*Realized in `internal/imagegen` (`image_generate`, `image_edit`, `Kind`), `agentkit` (`AttachImages`,
`CanAttachImages`, `ConversationImages`, `ToolEnd.Images`), `agentkit/openai` (`ImageClient`, a tool
call's pictures in a user message after its result), `internal/models` (`imageModel`, `imageApi`,
`pricePerImage`), `internal/hitl` (`WithCost`, `Detail.Cost`), `internal/serve` (`chat.tool`'s
`images`, `model.list`'s `imageModel`, `approval.request`'s `cost`); the app's answer, viewer and
approval sheet.*

**Problem.** A person wants the assistant to draw a picture, and to change it ("make it darker")
the way they would ask a person. A picture costs money and sends the person's words, and for an edit
their picture, to a provider; the result must show in the conversation, outlive a reload and go with
the chat, and the model must see it later to change it. Which model draws, and through which API, is
the owner's to say, as it is for every model.
**Decision.**
- **A model is a preset.** `models.json` names one preset `imageModel`: the image tools draw with
  it, no chat runs on it (it is not listed for one and cannot be named), and the Router builds no
  chat client for it. Its preset says how it is asked, `imageApi`: `chat` (the default; a chat
  completion with `modalities: ["image","text"]` that answers with data URLs, OpenRouter's way) or
  `images` (`/images/generations`, `/images/edits`, OpenAI's), on the endpoint and key the chats use;
  `images: true` says it takes pictures to change, which is whether `image_edit` exists;
  `pricePerImage` is what the owner says one costs. No `imageModel`, no attachment store: no tools.
- **Two built-in tools under one gate Kind, `image`**, whose target is the model's provider id.
  `image_generate {prompt, size?, n?}` makes one to four (no more than a message may carry);
  `image_edit {prompt, image?, mask?}` makes one from a picture of this conversation, the newest when
  none is named, else the one whose ref starts with what the model wrote (eight characters at
  least). The Kind asks in a chat and for an accepted agent, is off for remote devices and a spoken
  session, and an "always" covers that one model. Before it asks, the tool puts its estimate on the
  ctx (the owner's price times the pictures asked for, `hitl.WithCost`), and the approval shows it
  beside the question, which names the model; the result tells the model what the provider reported
  it cost. The description passes the egress scanner before the gate is asked.
- **What it makes is kept like a picture a person sent**: `attachment.Store.Put` sniffs and limits
  it and keeps it by its SHA-256, and the tool attaches it to its call (`agentkit.AttachImages`), so
  it is on the call's result message in the transcript, by reference. Release and sweep read every
  message, so it goes with the chat. A provider that answers with a link instead of the bytes is
  refused, never followed.
- **The model sees it as history.** The loader loads it within `historyImages` from the next turn
  on; OpenAI's API takes no picture in a tool message, so the adapter sends a tool call's pictures in
  a user message after the batch of results. The model names a picture by the ref the result gave
  it, and `ConversationImages` is all `image_edit` chooses from.
- **The app shows it as the answer's.** A top-level call's pictures (live, its `chat.tool` end;
  reloaded, its result message) go to the answer bubble, after its text, at the column's width. The
  viewer saves and shares a picture and, when the image model edits, offers Edit this, which puts the
  picture into the message being written; the words say what to change, and the newest picture of
  the conversation is the one the tool changes.

**Why.** A tool is the one way an effect is decided in this tree: the permission tree, the approval
on a second device, the audit in the inbox and the leak scanner all hold for a picture with no new
mechanism, and an agent or a voice session has none until the owner says so. The target is the model
because that is what the owner pays for and what the provider learns the words from — "always" for a
cheap model must not cover the dear one it is swapped for. The estimate is the host's (the owner's
price), never a number the model wrote, and the provider's own figure arrives only after the call,
which is too late to ask with. Keeping a made picture where a sent one is kept gives it the same
limits, sniffing, reload and release for free, and putting it on the tool result keeps the transcript
true to what happened: the call made it. Choosing a picture only from the conversation means a
prompt-injected model can send the provider nothing it was not already shown; a ref prefix spares the
model copying 64 characters. Edit this as a picture in the composer is a reply in a messenger: the
person sees what they are asking about, and the model is shown it.
**Rejected.** The image model as a chat preset that answers with pictures (every turn would pay for
an image model, and a chat's streaming answer has no place for one); the images on the final assistant
message (no provider takes a picture in an assistant message, and the call that made it would be lost);
inferring the API from the endpoint's host (the owner says it, as for every capability); fetching a
picture by its URL (a host nobody chose); a target of the prompt (a person cannot answer "always" for
words); a client-side cost table (prices change, and the owner already states the rest of a model's
facts); showing the model every image's ref in the text of every turn (tokens on every turn for a tool
used in few).

---

## ADR-36 — Tab pages are a native scroll-snap pager, not Swiper
*Realized in `mobile/src/app/shared/ui/pager.ts` (`n-pager`, `NPane`), `tabs.ts` (`[pager]`); the
Inbox, Automations, Extensions and Permissions pages.*

**Problem.** Switching tabs by swiping was a gesture that fired past a threshold and then played a
short slide: the content did not follow the finger, nothing of the next page showed while dragging,
and the underline jumped. It should feel like a pager — Swiper's feel — on iOS above all.
**Decision.** One pane per tab side by side in a horizontal scroll container with
`scroll-snap-type: x mandatory` and `scroll-snap-stop: always`; each pane is an `ion-content` of its
own. The browser drags, flings and snaps; the code only reads the scroll position (the underline,
which pane is shown, which panes are rendered) and scrolls to a tapped tab. The edge belongs to the
drawer and swipe-back through a strip with `touch-action: pan-y` in every pane, not through code that
cancels a touch.
**Why.** On iOS the drag is then UIKit's own scrolling: the platform's momentum, rubber band and
axis lock between the pager and a pane's vertical scroll, which no script reproduces exactly and
every script delays by a frame. Nothing to load (Swiper 14.5's core is 69 kB minified, its element
12 kB more), nothing to keep in step with Ionic's gestures, and the same structure Ionic itself
ships as `ion-segment-view`, which assumes `ion-segment` and so does not fit `n-tabs`. A pane per
`ion-content` keeps each tab's scroll position and lets a refresher live in it. `scroll-marker` and
`::scroll-button` are not in Safari, so the underline follows `scroll`/`scrollend` events (with a
timer where `scrollend` is missing).
**Rejected.** Swiper (core or Element): a JavaScript drag on `transform` that cancels the native
touch, a dependency, and `edgeSwipeDetection` doing in code what `touch-action` does in the
compositor. The threshold gesture it replaces.

## ADR-35 — A command on a server is its words, decided with its host, logged in with a key nobody shows the model
*Realized in `internal/sshgate` (the target and its matcher), `internal/ssh` (`ssh_exec`, `KnownHosts`),
`internal/permtree` (target type `ssh`), `internal/workspace` (`secretnodes.go`, `policy.go`,
`sshkeys.go`, the adapter of `ssh.Keys`), `internal/kinds` (`Spec.Confirms`),
`internal/secret/bitwarden` (an SSH key's `host` field), `internal/serve`
(`sshhost.*`) and the app (the approval sheet, the built-in SSH extension's page: its hosts, the keys
that log in there, an SSH key added through `secret.create`'s `sshUser`).*

**Problem.** "Install xyz on my homelab" ends on a server: a service to restart, a log to read, a
container to look at. The keys are in Vaultwarden already (ADR-28 planned the ssh consumer). Three
things make SSH harder than an HTTP header: the command is a shell line, so a rule that allows
`docker ps` could be talked into `docker ps; rm -rf /`; the host has a key of its own that must be
trusted before anything is sent; and the owner wants read-only commands to run without asking while
everything else asks.
**Decision.**
- **One built-in tool, `ssh_exec {host, command, as, timeout?}`**, governed by the Kind `ssh`. It is
  remote exec on the owner's own servers with the owner's key, not ADR-7's local `exec` (bucket C
  stays unbuilt): nothing runs on the machine nocturn is on.
- **The target is the login, the host and the command together**, `admin@fw.example docker ps -a`,
  one target type of the tree (`ssh`) whose pattern is `<[user@]host pattern> <command pattern>`: the
  host matched by netgate as for `net`, the command word by word, a lone `*` any one word and, last,
  any number of further words; inside a word `*` and `?` never take a `/` or a `.` starting a segment.
  So every target passes host AND command in one check, and one ask per call reaches the phone.
- **No shell interprets the model's command.** It is read into words with a shell's quoting only;
  operators, expansions, globs, braces, `~`, `#`, `!` and any control character are refused unquoted,
  before anything is asked, and so is a word that holds a backslash, however it was quoted. What
  leaves is every word single-quoted, so the login shell (which every SSH exec runs through, there is
  no other way) recognises nothing in it. **That login shell must be POSIX sh-compatible** (sh, bash,
  dash, zsh): single quotes keep everything literal only there. fish reads `\'` inside them as an
  escape, which the backslash refusal answers; csh expands `!` inside them, and other shells have
  edge cases of their own that no quoting on this side can know. A rule matches those words:
  `docker ps *` covers `docker ps ';' rm` and that runs docker with the argument `;`. A pipeline is
  `sh -c '…'`, which only a pattern naming `sh` covers.
- **The login is the secret's**, from its destination there (`admin@fw.example` in the item's `host`
  field, `--ssh-user` for a vault entry), never the model's; `user@host` in the call only picks among
  the logins the secret names.
- **Host keys are trusted once, by a person.** A host without a trusted key is read over a connection
  that ends before any authentication, and its key is asked about as Kind `ssh.hostkey`
  (`<host> <type> <fingerprint>`), every time, by whoever holds `ssh_exec`; an approved key goes into
  the workspace's `ssh-hosts.json`, outside the mount. Every later connection offers only the trusted
  key's algorithms and must see exactly that key; a changed key is refused loudly and not asked
  about until the owner removes the old one (the app's Extensions → SSH, `nocturn ssh forget`).
- **Order of the doors:** parse and egress-scan the command, the `ssh` check, the host key, the
  secret check (`<alias>@<host>`, as for http), and the key resolved inside the handshake, after
  the host proved its key. The scanner learns the key, each of its lines and its passphrase.
- **Defaults:** ask in a chat on `*`; agents, remote devices and voice off (no default row). An answer
  remembers the exact command, or the command's first word or two with `*`, or the same command on
  the parent domain; never every command, which the owner writes out (`<host> *`), and never a
  runner's first words with `*` (a shell, an interpreter, `env`, `sudo`, `xargs`, `docker exec` …,
  `sshgate`'s `runners`): their arguments are a command of their own, so `sh -c *` or `python3 *`
  is every command too.
- **Limits are settings:** `NOCTURN_SSH_TIMEOUT` (1 min), `NOCTURN_SSH_MAX_TIMEOUT` (10 min),
  `NOCTURN_SSH_MAX_OUTPUT` (64 KiB per stream, cut with a marker).
**Why.** A command's meaning is its words; matching words a shell will not reinterpret is the only
rule an owner can read and trust, and the only one whose bypasses are refused rather than
enumerated. Host and command in one target keep one question per call and let the owner allow
`systemctl status *` on one host only. Asking about a host key over its own throwaway connection
keeps a person's minutes out of a handshake that a server's login grace time would cut, and never
puts a key near a host that has not proven itself. The login belongs with the key because the key
was made for it.
**Rejected.**
- Host and command as two target types on one node, each its own check: two asks per call, a schema
  change of the tree for one tool, and no command rule per host.
- Matching the raw command string, or a deny list of operators in front of a shell: every shell has
  one more way (`$IFS`, `\n`, `${…}`, aliases) than the list.
- A `shell: true` mode beside the words: `sh -c` already is one, and visibly so in the rule.
- Trusting on first use without asking, `~/.ssh/known_hosts` of the user nocturn runs as (another
  program's file, and not per workspace), and accepting a changed key with a second ask (the one
  moment a person is least able to tell).
- Password logins, agent forwarding, port forwarding, a PTY: not needed for one command, and each a
  wider door.
- SFTP file tools now: `ssh_read_file`/`ssh_write_file` need a second protocol (`pkg/sftp`) and a
  path target per host; `cat` and `sh -c 'cat > …'` under ssh rules cover the first uses.
**Open.** Each is the stricter reading, built.
- *A host key is one per host and port*, of the type the first connection got; a host that rotates
  to another algorithm is a changed key.
- *A key pinned in the item* (a `host_key` field) is not read yet; every host is trusted by a person.
- *Arguments still change what a program does* (`find -delete`, `git log --output`); the patterns are
  words, not semantics.

---

## ADR-37 — Nocturn grows through declared extension points, each a registry, each call through the tree
*Decided; realized for widgets, watches, settings and the profile in `internal/widget` (`Kinds`,
`Builtin`), `internal/plugin` (`extend.go`), `internal/form`, `internal/profile`.*

**Problem.** Every capability a household wants next — a fuel price on the home panel, a parcel
followed until it arrives, a weather plugin that knows where home is — could be built as app code
and daemon code per thing. That is the shape that does not scale and cannot be trusted: each one a
new screen, a new special case in the gate, a new place a plugin's wishes are read from.
**Decision.** A capability arrives through a declared extension point, never through code per
extension. Each point is data in a manifest, read and validated without running anything, and every
effect it leads to is a tool call through the permission tree under a holder of its own. The points:

| point | declared in | what decides it |
|---|---|---|
| tools and their targets | `plugin.json` `tools` (`target`), `manifest.json` `targets`, `mcp.json` | the tool's node, its target patterns |
| secrets | `credentials`, `secret:` | secret nodes (ADR-28) |
| widget templates | `plugin.json` `widgets` | `widget:<name>`'s column, accepted by the owner |
| settings | `plugin.json` `settings` (a flat form) | typed config values, `config.json` |
| profile fields | `plugin.json` `profile` | `profile/<field>` in `ext:<name>`'s column |
| chat views, device tools | to come | — |

The rules every point keeps: (1) **data, not code** — a view, a control, a refresh, a condition, an
action is a name and a configuration; custom drawing exists only in the rich-output sandbox
(ADR-33). (2) **A registry per point** — the kinds of each point are small implementations behind
one interface, registered by name (`widget.Builtin`); the engine has no switch over them, and a new
kind is one file and one line. (3) **Validated where it is read and where it is published** — the
loader and the catalog's build run the same parser (`plugin.ParseManifest`), so what would not load
never ships. (4) **A holder of its own, starting with nothing** — whatever runs on its own (a widget,
a watch, a plugin's code) is a column of the tree; what it may call is a request the owner accepts,
as for an agent, and no answer ever widens it. (5) **No core code names an extension** — the demo is
a manifest too.
**Why.** R5 and R6 of the tree (one mechanism, everything visible) extended to growth: a community
plugin adds a widget by writing JSON, the owner sees every call it can make before it makes one, and
the daemon's code does not change.
**Rejected.** Plugin-supplied view code outside the sandbox; a widget kind per integration; settings
as free text (a value reaches prompts and arguments; a typed one cannot carry a paragraph).
**The catalog is a shop (the Library).** The published catalog (`catalog/`) arranges its entries on
shelves by what they do for a household, never by what they are made of: `library.Categories` is the
registry (Everyday, On the go, Home, Mail & calendar, Money, Work, Reading & research, Developer),
sent with the catalog (`library.catalog` `categories`), and each `entry.json` names one, with a
`publisher`, an `example` of what to ask it, a one-line `pitch` and `featured` (two or three). Every
widget template brings a `demo` answer that its own mapping and view draw (`widget.Template.Preview`,
sent as `TemplateRequest.preview`), so a card shows the widget with the renderer Home uses rather than
a screenshot nobody keeps true. The catalog's build checks all of it (`checkShelf`,
`catalog_test.go`); the loader checks a demo when there is one. Signing (ADR-19): the pitch, the
publisher and the example are claims a person picks by, so they join the signed listing; the shelf and
featured are the catalog host's arrangement, like the order and the set, which no signature covers
either. An entry signed before its claims existed keeps verifying without them, and the daemon drops
the unsigned claims rather than the entry. Catalog schema 2 adds these fields; a build reads 1 and 2.

## ADR-38 — A widget and a watch are one engine: a source, a refresh, a mapping, under their own holder
*Realized in `internal/widget` (the engine, its registries, the store `widgets.json`, the tools),
`internal/workspace` (`standing.go`, `standing_items.go`), `internal/serve` (`widget.*`). Glyphs and
ambiences: `internal/widget` `decor.go` (the ambiences, and Lucide's list of glyphs) and `lookup.go` (the mapping's lookup), drawn by
the app's `shared/blocks/glyphs.ts`, `ambiences.ts`, `glyph.ts` and `ambient.ts`.*

**Problem.** A household wants a few live facts at a glance (the cheapest fuel near home, the next
train) and a few things followed without looking (a parcel, a price below a bound), from tools the
assistant already has. Both are a tool call made again and again with nobody watching — exactly the
call the tree is strictest about.
**Decision.**
- **One engine.** A widget and a watch are a *source* (a tool that declares it only reads, with fixed arguments;
  a string may name a parameter, `{{param.x}}`, that a control sets), a *refresh* (interval with a
  daily window, a push from an MCP resource subscription through the `Pusher` hook, or the lead-up to
  a work item), and a *mapping* of the answer to named values (a bounded selector language with pure
  filters: it reads, it never runs). A widget then renders a *view* (stat with trend, list,
  countdown, status, and a chart: a block of the show tools' kind `chart`, drawn by the same
  renderer as `show_chart`'s; a glance may carry a *glyph* (any Lucide icon, by name) and an *ambience* (a fixed set), named
  in the view or chosen by a mapping *lookup* whose every word is valid, so an answer chooses
  among drawings the app can draw and never names one) with *controls* (segment, picker over options or the household's
  places, drill-in, action key); a watch decides a *condition* (changed, threshold, predicate; on
  the run it becomes true) and runs *actions* (notify, create, update or add to a work item). One loop runs both behind one interface.
- **Its own holder.** A widget runs as `widget:<name>`, a watch as `watch:<name>`; both start with
  nothing. A widget made from a plugin's template runs instead under the template's column,
  `widget:<plugin>/<template>`, while the template's request is accepted and the widget lies within
  it (ADR-40): it then needs no acceptance of its own. Its request is enumerated, never guessed: the source with every value each control may
  set, and each action key's call. A parameter is fixed, or set by a control and then one of the
  values the control offers; a refresh whose value its controls no longer offer is refused before
  the call. Accepting writes Allow on the exact targets the refreshes reach
  (read with the tool's own target mapping), Ask on the node of a tool an action key calls. A refresh
  has no approver, so an Ask there is refused (`denied`); a key pressed is a person's call and asks
  them. What is accepted is the request's hash: the calls, what a plugin's code
  reaches for a call of its tool (its declared hosts on the base tools it uses), and for a watch also
  its condition, its actions and the mapping they read, since a watch creates and notifies with no
  call of the tree. A changed description, or a new place that a picker offers, waits for the owner
  again, and an acceptance of what was shown before does not count for it; an
  update or a removal drops the column.
- **The assistant makes them with tools** (`widget_create` … `watch_delete`, Kind `widget`, asked
  in a chat); making one allows it nothing beyond an accepted template it lies within. A plugin
  offers templates (ADR-37), whose source and action keys call only the plugin's own tools, and whose
  request is accepted once, with the plugin (ADR-40).
- **Costs are bounded**: 24 of each, a minute between runs at least, 600 refresh calls an hour per
  workspace, a backoff doubling per failure up to six hours, widgets paused when no device looked
  for half an hour (`Limits`).
- **Work items through a port.** `widget.Items` is what a widget shown in an item and a watch that
  follows one reach; the workspace satisfies it over `internal/work`, and a watch ends with its item.
**Why.** The tree already says who may call what; a standing call is one more holder, so the owner
reviews a widget exactly as an agent, sees every target before the first call, and no refresh can
ask anyone at 3 a.m. Declarative mapping keeps a widget a description: nothing a tool answers can
change what the widget calls (results never reach arguments) or how it is drawn.
**Rejected.** A JavaScript mapping (code from the model or a plugin running on every refresh);
widgets calling as the chat (they would borrow what a chat was allowed); asking on a refresh; one
holder for all widgets (a fuel widget would hold what a garage key holds).
**Open.** The push hook is designed (`Pusher`, the `push` refresh), not wired: the MCP client
declares no capabilities yet. The three demo plugins (`catalog/extensions/fuel-prices`,
`db-departures`, `open-meteo`) are written and tested but not yet signed, so the catalog does not
publish them.

## ADR-39 — The household profile is a typed store; an extension reads only the fields it was granted
*Realized in `internal/profile`, `internal/form`, `internal/plugin` (`extend.go`), `internal/workspace`
(`household.go`), `internal/serve` (`profile.*`).*

**Problem.** A weather plugin needs where home is; a fuel plugin a radius; a train plugin a station.
Asking the model to pass them on every call leaks memory into arguments; letting a plugin read memory
hands it everything the assistant knows.
**Decision.**
- **A profile** per workspace (`profile.json`, outside the mount): named places (address,
  coordinates), language, units, time zone — typed and validated, nothing free-form beyond one line
  of address. Each field is one descriptor (its check, what an extension granted it is handed, what
  is missing of it, how a change sets it), so a new field is one entry. The assistant reads it with `profile_get` and changes one field with `profile_set`
  (Kind `profile`, target the field, asked by default; "always" per field). Its system prompt says
  what is missing and that it may propose values it remembers but writes them only with the tool.
- **A plugin declares** the fields it reads (`profile`) and is handed, on every call, only those its
  column allows at `profile/<field>` — a node per field, Off until the owner grants it. Memory never
  reaches a plugin.
- **Settings** are a flat form in `plugin.json`; each property becomes a typed config entry, so
  `config.json` and `nocturn config` are the one store, and the code is handed the values typed with
  their defaults. A free-text setting is refused.
**Why.** A field granted to an extension is a cell like any other, visible and revocable in the tree;
typed values cannot carry instructions into the arguments or prompts they reach.
**Rejected.** Plugins reading memory; one grant for the whole profile (the weather does not need the
language); a free-form profile.

## ADR-40 — A block is fixed or live and stands in any place; a live block's definition is accepted once
*Decided; being built in steps (`.agents/docs/live-blocks-plan.md`). Realized so far, step 1 (one
registry, one shell; app only): the app's `shared/blocks/registry.ts` (`BLOCK_KINDS` holds every view
kind; `stat-view.ts`, `list-view.ts`, `countdown-view.ts`, `status-view.ts` moved in beside the show
kinds, `words.ts`, `model.ts`), `renderer.ts` (`BlockRenderer` takes `compact`), `block.ts` (`app-block`
draws a fixed block in a chat, bare, and compact as a panel's cell with a live block's state and
controls; `cell.scss`, `controls.ts`), `live.ts` (`LiveBlock`, `frameBlock`); `shared/widgets/` keeps
only the controls (`BLOCK_CONTROLS`) and the request sheet; `features/home/widget-block.ts` makes a
widget a cell, and `widget-panel.ts` draws it with `app-block`. Step 2 (definitions declare and are accepted once): `internal/widget` `definition.go`, `internal/plugin` `point_widgets.go`, `internal/workspace` `definitions.go`, `library.install` and `widget.acceptTemplate`. Step 4's first half (Home's
order and sizes, brought forward): `internal/widget` `layout.go` (`Pin`, `Engine.Home`, `Arrange`,
`Kinds.RegisterView` with each view kind's `Sizes`), the store's `home`, `widget.layout`
(`internal/serve/widget.go`), `widget_create`/`widget_update`'s `size`; the app's `BLOCK_KINDS`
`sizes`/`size` (checked against the generated `core/protocol/view-sizes.ts`), `BlockRenderer.compact`
carrying the size, `features/home/arrange.ts` and the panel's arrange mode.*

**Problem.** The assistant shows blocks in a chat (ADR-33), fixed snapshots; a widget (ADR-38) is a
live source drawn as a view, but it stands only on Home and the assistant cannot show one in the
conversation. A chart is already both. And a widget is accepted one by one, so a household that uses
a plugin's template in three places is asked three times.
**Decision.**
- **One block, three axes.** A *view* from one registry (`chart`, `table`, `diagram`, `html`, `stat`,
  `list`, `countdown`, `status`; one renderer each, in every place); *data* fixed (the body) or live
  (a *definition*: ADR-38's source, refresh, mapping, view and controls; its newest frame is the
  body); a *place*: a chat message, a work item, Home. Pinning adds a place, never a copy. A watch
  stays a source without a view.
- **A definition declares what it needs**: its calls (tools, and the values every parameter that
  reaches a target may take), its refresh (shortest interval; background or only while watched),
  and the places it may stand with their lifetime (`chat`, `item`, `pinned`).
- **Accepted once.** A plugin's templates are reviewed with the plugin at install (and again at an
  update that changes their request); a definition the assistant writes, the first time it is shown.
  Then nothing asks within it: any chat, any item, Home, every refresh. A call outside it asks.
- **Its own holder** per definition (`widget:<plugin>/<template>`, `widget:<name>`), in a chat as on
  Home: a live block never borrows a chat's grants, and one definition never holds another's.
- **Read-only sources.** A source's tool must be declared read-only (built-ins in their spec, plugin
  tools `readOnly`, MCP `readOnlyHint`); action keys stay a person's press and ask.
- **Pins.** The assistant pins and unpins (`pin`, `unpin`, `pins`) within a definition's places
  without a permission question; when it does is advice: pin when asked, otherwise offer and pin on a
  yes; a plugin's bundled SKILL.md says when to offer. The owner pins, unpins and makes widgets from
  templates by hand through the same `block.pin`/`unpin`. A pin may end at a date or with an item.
- **Cost.** A block in a chat refreshes only while a device has it on screen; ADR-38's limits hold.
- **Home is arranged, as data on the daemon.** Home is an ordered list of pins, each a widget and a
  size; the store keeps it beside the widgets (`widgets.json` `home`), so phone and desktop show the
  same order, and `widget.layout` (manage) sets it and reaches every device. Sizes are abstract, never
  pixels: `small` (half a line), `wide` (a line), `tall` (a line, taller); each view kind declares the
  ones it reads well at and its default where it is registered (a glance small or wide, rows and
  curves wide or tall), and an arrangement or a tool's `size` outside them is refused whole. The app
  draws them by its registry, which a test holds to the daemon's. Step 4 carries it on: a pin there is
  `{block, place, size, until, by}`, the list's order is the place's order, `home` becomes the pins of
  place `home`, and `widget.layout` becomes `block.arrange {place, pins}`; the sizes stay the view
  kinds'. A work item's pins will be arranged the same way.
**Why.** One mechanism for everything shown, one question per thing the owner decides on, and the
tree's rule that whatever runs on its own has a column of its own, starting with nothing.
**Rejected.** Live blocks running on a chat's grants (borrowed rights, and a background job nobody
accepted); acceptance per block or per place (asked again for the same thing); a second renderer
set for widgets; Home's order kept per device (phone and desktop would disagree); sizes in pixels or
grid cells (a phone and a desktop draw the same arrangement at different widths).
**Open (step 2).** Each is the stricter or the simpler reading, built; the owner may decide otherwise.
- *The household's places are one declared value*: a template's picker over them is accepted as "any
  of the household's places", and its column follows them (a rule per place added or dropped with the
  place, nothing else touched). The alternative, a new place as a new target that asks again, would
  ask after the install.
- *A widget accepted on its own before keeps its own column* and runs on it until the owner accepts
  its template; nothing is carried into the template's column, so nobody gains a right silently.
- *`watched` means "a device looked at the widgets within five minutes"* (`Limits.Watching`) until
  step 3's `block.watch` says which block is on screen.
- *An edited template column survives reloads*; a changed request drops it, and only `widget.revokeTemplate`
  takes an acceptance back.

## ADR-41 — nocturn's model: one home per noun, references not copies, one way per action
*Decided with the owner; the nouns, the rules and the deviations being fixed are in
`.agents/docs/model.md`, which every feature is checked against.*
*Realized so far: an extension is a kind with its connections under it, no Connections area —
SSH, Mail and each secret-source provider are built-in extensions whose pages hold their hosts, the
mailbox and the sources (`mobile/…/features/extensions/built-in`), Settings keeps only settings; the
kinds of secret source are a registry (`internal/secret/provider`), their forms declared and drawn,
not coded. The rest is model.md's rounds.*

**Problem.** Features were each built cleanly but without one line through them: a credential could
be set in six ways (vault entries and MCP tokens from the CLI, a Vaultwarden source in a sheet, a
plugin key as a plain setting, the mailbox and SSH keys with commands of their own), holders were
scattered over four screens, and pages restyled shared patterns.
**Decision.** nocturn is made of a fixed set of nouns — workspace, holder, place, grant, secret,
extension, block, item — each with exactly one home in the app and one store in the daemon. Seven
rules hold everywhere: one home per noun (other screens link there); reference, never copy (a
consumer names a secret, a profile field or a block; a new value is "create a secret, then refer to
it"); decided once, where it is decided; declared, not coded (ADR-37's registries); one way per
action on every surface (app, terminal UI and CLI call the same workspace function, and the app can
do what the CLI can or says why not); secret values travel only privately; one building block per UI
pattern. A deviation is a bug in the feature or a change to the model, never a quiet exception.
**Why.** A household should learn nocturn once: where a thing lives, how it is reached, when it is
asked. The same nouns on every screen and in every store make that possible, and make a review a
check against one page.
**Rejected.** Fixing each inconsistency where it is noticed (the cause is the missing line, not the
instance); a style guide alone (the deviations were in data and flows as much as in looks).

## ADR-42 — A mail's body is Markdown; the daemon renders its HTML, the app edits it as rich text; it carries files nocturn holds
*Realized in `agentkit` (`FormatMarkdown`), `internal/mail` (`render.go`: goldmark; `compose`:
multipart/alternative; the scan of the rendering), the app's `shared/ui/rich-text*.ts` (`n-rich-text`
and its Markdown serializer), `shared/form` (`MarkdownField`, a line in `FORM_FIELDS`), the call
editor (`call-form.ts`, `call-editor.ts`) and `shared/markdown.ts` (`renderOutgoing`).*

**Problem.** The owner wants a mail draft with bold, a list or a link. `mail_send` sent text/plain
only, and the draft's editor was a text area. Mail is model output leaving the household: whatever
makes it richer must not let the model write markup the recipient's client runs or fetches, and what
the owner approves in a draft must be what is sent.
**Decision.** The body is Markdown, declared by the schema (`format: "markdown"`, as an address is
`format: "email"`, ADR-32), and its description tells the model what it may use. The daemon sends
`multipart/alternative`: the Markdown as written (`text/plain`, readable as it is) and HTML it
renders itself from that Markdown with goldmark (`text/html`): safe by default (no `WithUnsafe`), and
narrowed further — raw HTML is written as the text it is, a link survives only to http(s) or mailto
(any other keeps its words), a picture becomes a link to it (a remote image is a fetch on opening), a
line break stays one, a quote gets an inline rule. The HTML is a pure function of the approved
arguments, made at sending; nobody hands the mailbox HTML. The leak scanner reads the rendering's
text too, where `hunter2-**und**-mehr` shows as the value it hides. In the app any tool property of
`format: markdown` is drawn by the form's field registry (`FORM_FIELDS`, one line) as `n-rich-text`:
a contenteditable loaded from the Markdown, the browser's own editing commands, a small serializer
back to Markdown, plain-text paste; bold, italics, two lists, link and quote on Mono cap keys with
Cmd/Ctrl+B, I, K; PREVIEW (and an answered draft) shows it rendered by `renderOutgoing`, marked under
the daemon's rules, so the preview is the mail as it arrives. The call editor hands the registry a
string whose format it has a kind for and knows no tool.
**Why.** Markdown is what models write well and what reads as text in a client without HTML, so one
string serves the model, the owner's editor, the plain part and the approval; rendering in the daemon
keeps the one rendering that leaves in the one place that is trusted, from the approved string alone.
**Rejected.**
- *HTML from the model*, sanitised: every sanitiser is a list of what to remove, and the model would
  be writing markup to a third party.
- *TipTap/ProseMirror with a Markdown serializer*: well over 100 kB minified for five marks, and a
  document model to keep in step with Markdown; the contenteditable editor is about 11 kB.
- *Rendering the HTML in the app and sending it with the call*: the approved arguments would no longer
  determine what is sent, and the daemon would be trusting markup from a device.
**Open.** Two renderers of one Markdown (goldmark, marked) can differ at the edges (an odd emphasis
run, a table's alignment); the five things the editor writes render alike, and both apply the same
link, picture and raw-HTML rules. A live approval of a `mail_send` (not parked) still shows the
clipped one-line summary of the arguments (`hitl.Summarize`, on purpose), not the rendered mail.

### Attachments
*Realized in `internal/mail` (`attach.go`: `Attachment`, `Files`, the caps, `DetectType`,
`SafeName`; `compose`: multipart/mixed; `client.go`: `Received`, `Client.Attachment`;
`mail_attachment_save`), `internal/tools` (`ReadKind`), `internal/workspace` (`mailfiles.go`,
`decideRead` in `policy.go`), `agentkit` (`FormatAttachment`), `internal/serve` (`work.files`); the
app's call editor (`call-files.ts`).*

**Problem.** The owner wants a reply to carry the invoice from the workspace or the photo from the
chat, and wants the assistant to read the PDF a mail brought. A file is the fattest exfiltration
channel there is, and a path the model writes must never reach beyond what the tree lets it read.
**Decision.**
- **`mail_send` names files nocturn already holds, never bytes and never a host path**:
  `attachments`, each `{path}` (a workspace file; a document of `knowledge/` is one) or `{ref}` (a
  kept file: a picture the conversation carries, one `image_generate` made, or one the owner added to
  a draft on the phone), with an optional `name`. At most 10, at most 10 MiB together. A path is
  cleaned and opened through an `os.Root` on the mount, and **its read is put to the gate as
  `file.read`**, a Kind decided by `file_read`'s node for the holder (and an extension's column):
  a holder that may not read the workspace with `file_read` cannot have any other tool read a file
  of it either; its Ask is never remembered, since the answer would be one about `file_read`. A ref
  goes only when the turn's conversation carries it (the rule of `work_create` and `image_edit`) or
  the owner approved this very call.
- **The files are read before anybody is asked about a recipient**, so a call naming one it may not
  send fails at once; an approved draft reads them again from the approved arguments, so what
  `compose` sends is still a function of those alone.
- **What goes out is typed by its bytes and named safely**: net/http's sniffer, the name narrowing
  only plain text (`.csv`) or a zip (`.docx`) within the family the bytes show; the name cut to its
  last element, without control, quote, separator or format characters, at most 100 bytes. The
  message is `multipart/mixed`: the body's `multipart/alternative` first, then each file base64 with
  `Content-Disposition: attachment` and the name in RFC 2231 form when it is not ASCII, beside an
  ASCII stand-in. The leak scanner reads every name and the content of every text attachment.
- **A draft shows its files as rows** (name, type, size, a picture's preview) under the body: the
  schema marks the property's items `format: "attachment"`, so the call editor draws them without
  knowing the tool; their facts come from the daemon (`work.files`, read as sending would read them,
  a workspace picture kept by content for the preview), never from the model's words. The owner
  removes one or adds a photo or a PDF from the phone (uploaded as a chat's picture is); either is an
  edit, so the key reads "Hold to send" and the approved arguments are the owner's.
- **Reading lists, saving is a write**: `mail_read` lists a message's attachments (`id`, the sender's
  name and type, decoded size, at most 50); `mail_attachment_save {message, attachment, path?}`
  saves one into the workspace (default `mail/<name>`), governed by the `file` Kind with the path as
  target, so it asks in a chat and an agent has it only when given. It never overwrites, holds at
  most 25 MiB, and is not read-only, so no widget or watch reads through it.
**Why.** Naming what nocturn holds keeps every file under a rule that already exists (the mount's
confinement, `file_read`'s cell, the conversation rule for kept files) instead of a new list of
what may be sent; deciding the read on `file_read`'s node rather than a new column means the owner
answers "may this holder read my files" once. Types from bytes because a name is the model's (or a
sender's) claim.
**Rejected.** Bytes in the arguments (base64 in the model's output and in the transcript); a host
path with an allowlist of folders (a second tree); a path target on `mail_send`'s node (one node
decides one target type, and the recipient is what the owner decides about); scanning a PDF for
secrets (its text is compressed; the scanner would see nothing and claim it had looked).
**Open.** A binary attachment is not read for secrets. A workspace file can change between the
draft's preview and the send; the send reads it again and the result names what went. The phone
adds pictures and PDFs only, the kinds the kept-file store takes. A received attachment's name and
type are the sender's words until it is saved and sniffed.

---

## Trust boundary — Variant A: loop in the host, plugins/skills in WASM
**Chosen** and current. Alternative B (loop + plugins both in WASM) kept open.

| | A: loop in host (**chosen**) | B: loop + plugins in WASM |
|---|---|---|
| LLM keys | never in the sandbox | must be brokered |
| Isolation | foreign code isolated; gate + HITL against the *effect* of injection | the loop is isolated too |
| Complexity | low, idiomatic Go | high (loop + LLM I/O over the ABI) |
| Injection defense | **identical** (comes from gate + HITL) | identical |

**Why.** Injection defense comes from per-action gating + out-of-band HITL, not from where the loop runs.
A is simpler, same net security, and keeps keys out of the sandbox. Keep the host-function boundary
abstract enough that `agentkit.Session` could move to B without a rewrite.

## wazero over Wasmtime — honest runtime placement
**Costs.** wazero is WASIp1-only, no component model (upstream: "not planned"), no fuel. So: no typed
WIT interfaces and no WIT→tool mapping (we supply our own manifest/schema layer), coarser WASIp1, CPU
bounded only by context deadline + memory-page cap, and component tools from Wassette/wasmCloud need a
shim.
**Why still right.** A CGo-free single binary, and **every host import is your Go function** — the
boundary is maximally auditable, wrappable, revocable.
**Escape hatch.** Keep the host-import interfaces abstract enough for a later wasmtime-go/component
backend.

## LLM provider — go-openai + native tool_calls
**Decision.** go-openai for the chat call, native `tool_calls` rather than a parsed prompt protocol,
arguments JSON-Schema-validated with unmarshal-and-retry on error.
**Why it stays contained.** Since ADR-11 this is the only place the dependency exists: reachable through
one adapter module and nothing else. *Realized in `agentkit/openai`.*
