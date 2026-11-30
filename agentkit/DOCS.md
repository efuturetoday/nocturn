# agentkit — ecosystem design

A small family of Go modules for building AI agents and chat sessions: a zero-dependency engine, a
provider adapter, a permission layer, ready effect tools, and a composition root. This document is
the **cross-cutting design and mental model** — the stuff that spans modules. For the reference of
any type or function, read the package's doc comments: **`go doc ./<module>`** (they are the source
of truth and never drift).

---

## The modules

```
agentkit          engine (zero third-party deps): Session/Once, the LLM & Tool & Store & Logger
                  ports, ToolSet/SkillSet, Agent/AgentTool, the Event stream, turn guards, Schema
agentkit-openai   LLM adapter over go-openai: streaming SSE, native tool calls, usage
agentkit-gate     permission layer: Policy/Ruling/Recall, Grant/Grants, Approver, Check
agentkit-runtime  composition root: New(llm, WithTools/WithGate/WithSession) → ready Sessions
```

Dependency direction (each depends only on what it must):

```
runtime ─┬─▶ agentkit          agentkit → stdlib only
         └─▶ gate ──▶ agentkit  openai   → agentkit (+ go-openai)
                                gate     → agentkit
```

The engine stays dependency-free by pushing every external thing behind a **port** (interface) and
every provider/effect into a **separate module**. A consumer picks the modules it needs; `runtime`
wires them.

---

## Design principles

1. **Zero third-party deps in the engine.** Anything that would pull a dependency (an LLM SDK, a
   tokenizer, a YAML parser, a permission model) is a port with the implementation in another module.
2. **Ports & adapters.** Every boundary is an interface — `LLM`, `Tool`, `Logger`, `Store`,
   `gate.Policy`, `gate.Approver`. The core depends on the interface; you supply the adapter.
3. **The engine is policy-blind.** It has no notion of permission or safety. A tool carries its own
   gating **inside `Call`**; `agentkit-gate` is one way to add that, layered on top — never baked in.
4. **Name things what they are.** No ambiguous name explained by a comment (`TokenCount` not "usage",
   `WithTimeout` not "budget"). Opaque types with constructors where a zero value would be unsafe.
5. **Fail closed.** A forgotten field must never silently mean allow-all / permanent / any-host.
   Zero values are the safest option (`gate.RecallNever`, deny-by-default).

---

## The two axes of control

Two orthogonal questions, two mechanisms — keep them separate:

- **Cage — which tools an agent HAS at all.** This is `agentkit.ToolSet` + `Select`: a static,
  set-once bound. A tool outside the set is *unreachable* (the model never sees it). Bounded, known,
  chosen up front (a checklist / template), never asked at runtime.
- **Gate — what a tool may DO.** This is `agentkit-gate`: a per-action allow / ask / deny, with a
  human prompted out-of-band on the risky ones and the answer remembered. For runtime, unbounded,
  discovered targets (which host, which path) — deny-by-default, ask-on-new, remember.

Hosts are *unbounded* (discovered at runtime) → deny + ask-on-new. Tools are a *bounded* known set →
pick up front. That difference is why they are different mechanisms.

---

## The turn loop and the frame model

A **turn** drives one user input to a final answer: ask the model for the next step; while it returns
tool calls, run them **in parallel** through the tool set and feed the results back; stop on a final
answer or when a guard trips. Results match their calls by **native id**, never positionally — this
is what makes parallel execution safe.

The turn is also the **resolution boundary** for what the model is given. Tools, skills and the system
prompt are supplied as functions (`WithToolsFunc`, `WithSkillsFunc`, `WithSystemFunc`; the value forms
are sugar over them) and asked **once, at the top of a turn**. A consumer whose world changed between
two turns — an extension installed, a server connected — is therefore answered by the very next
message, with no session to reopen. A turn already running keeps the set it was handed: the model is
given a tool list and plans against it, so a tool must never vanish between two calls it already
decided to make together.

The output is a one-way **event stream** (`Subscribe()`), a sealed union the consumer type-switches
over. Every event carries a **`Frame`**: the id of the enclosing call (`0` = the top-level agent). A
tool call opens a frame whose id is its `ToolStart.ID`; everything emitted inside carries it. Because
a **sub-agent runs inside an `AgentTool` call**, all of its events carry that call's id as `Frame` —
so the main and sub-agent streams are **fully differentiable**: group by `Frame`, render each
non-zero frame as a nested (collapsible/hideable) card, nest to any depth. Ids are call-instance
identity (a counter in ctx), not tool identity (the name is that) — the same tool called twice, or
nested, each gets a fresh id. Nesting works because ctx flows into every `Call`.

A turn's **input** is text, the images that came with it, and optionally the model and effort it
asks for (`Session.Submit(Input)`). A message's content is its text plus `Images` — the
provider-neutral form; each adapter renders the two as its provider's parts. A transcript keeps an
image's `{MIME, Ref}` only: `WithMedia(loader, history)` loads the bytes per turn, every image of the
input and the newest `history` earlier ones, and the rest reach the model as an `ImageNote`. An
adapter whose model takes no images refuses a turn whose input carries one (`ErrNoImageInput`,
`TextOnly`) instead of dropping it. A spoken input carries its recording as `Audio` (`{MIME, Ref,
DurationMs}`) beside its text, which is its transcript or empty: `WithMedia` loads recordings by the
images' rule (the turn's own and the newest `history` earlier ones, counted apart), an adapter whose
model hears audio sends them (`Heard`), and one whose model does not drops them (`NoAudio`), so the
model reads the transcript or an `AudioNote`; a recording with no transcript on the turn's own input
is refused there (`ErrNoAudioInput`). `Said` is a message's words for surfaces without a player.
An input may carry a `Context` for the model beside the person's words, with a `ContextLabel` that
names it: the user message keeps both apart from its `Content`, a surface shows the words and the
label, and the model is shown the context, a blank line, then the words (`Shown`).
A tool's result is text, and a picture a tool made rides beside it: `AttachImages(ctx, images...)`
puts it, by `{MIME, Ref}`, on the call's result message (`Message.Images` on the `RoleTool` message)
and its `ToolEnd.Images`, and on every call around it up to the turn's own (a sub-agent's turn keeps
its own); `CanAttachImages` says whether anything will keep them. From there it is history like any
image, loaded within `history` from the next turn on; an adapter shows it where its provider takes a
picture (OpenAI: a user message after the batch of results). `ConversationImages(ctx)` is the
images of the calling turn's conversation, newest first — what a tool that changes a picture
chooses from. The
model and effort are opaque names carried on the turn's
ctx (`ModelFrom`, `EffortFrom`), from the input or the session's `WithModelFunc`/`WithEffortFunc`,
which are asked once per turn like the tools; an LLM that routes between models reads the name.

---

## Guards and budget inheritance

Every turn is bounded on independent stop dimensions — round-trips (`WithMaxSteps`), pausable
wall-clock (`WithTimeout`; time spent waiting on a human doesn't count), and cumulative billed tokens
(`WithTokenLimit`, from the provider's usage — no tokenizer). A turn ends on whichever trips first.

Time and token spend are **depletable, global** resources carried in ctx and **shared across
nesting**: a session installs its budget only if none is present, so a sub-agent **inherits** the
outer pool. A parent's limits therefore cap the parent *and all its sub-agents together*; a
sub-agent's own budget applies only standalone. `maxSteps` is the exception — a per-run valve, never
inherited (a step count is not a depletable pool).

A sub-agent **tree** is bounded on four axes, because a depth cap alone lets a tree fan out wide:
(1) the shared tree-global budget (primary — caps total cost regardless of shape); (2) `WithMaxDepth`
(refused with `ErrMaxDepth`); (3) `WithMaxSpawns` (a shared population counter — the fan-out guard
depth can't provide); (4) the per-agent toolset (an agent can only spawn the `AgentTool`s in its set;
omit them and it's a leaf, which also prevents A→B→A cycles). Depth and population inherit like the
budget, so a sub-agent can't reset them.

---

## Sub-agents

A **sub-agent is just a tool.** `AgentTool` wraps an `Agent` (name + instructions + effort) as a
`Tool` whose `Call` runs the agent to a final answer over the input, scoped by the `ToolSet` the
caller passes (`nil` = leaf, `Select(keep)` = subset). Nesting, event differentiation, budget
inheritance and spawn guards all fall out of ctx propagation — there is no separate sub-agent
subsystem. Contrast **multiplexing** (many independent top-level conversations) which is *horizontal*
and the consumer's job (a `map[id]*Session`, its own eviction policy) with sub-agents which are
*vertical* and the library's.

---

## Schema portability

A tool's parameter schema is a **canonical `*Schema`**, not raw JSON — built with `Object`/`Prop`/
`String`/… or mapped from a foreign JSON Schema with `ParseSchema`. The model holds only the
**portable subset every provider accepts** (type, description, properties, required, items, enum, and
nesting — the OpenAI ∩ Anthropic ∩ Gemini intersection). Each adapter **renders** it to that
provider's dialect (e.g. Gemini uppercases types and forbids `additionalProperties`). Because the
model can't even express an unsupported construct, there is **nothing to strip** — no blocklist, no
sanitizer. Validating call *arguments* against the schema stays the tool's own job inside `Call`.

---

## The permission model (agentkit-gate)

The engine is policy-blind; `agentkit-gate` adds human-approved, remembered permission by wrapping
tools and reading a `ctx`-installed policy. The shape:

- An **`Action{Kind, Target}`** is what's gated — `Kind` is a tool name *or* a shared axis like
  `"net"` (so one host allowlist covers every network tool); `Target` is the runtime host/path. A
  tool may declare where its arguments carry that Target (`gate.WithTargets(t, "/url")`, read back
  as `gate.Targeted`), so a policy deciding a call ahead of time reads it as the tool does.
- A **`Policy`** returns a `Ruling` — `Allowed()`, `Denied()`, or `AskWith(recall)`. The `Ruling` is
  opaque and built only through those constructors, so an ask can never silently default its recall.
- **`Recall`** (`Never` < `Session` < `Always`, zero = `Never`) caps, per Kind, how long an approval
  may be remembered. An irreversible Kind uses `RecallNever` → asked every time. `Check` remembers at
  the **more restrictive** of the policy's cap and the human's choice (`min`).
- An **`Action{Tool, Kind, Target}`** is what is checked; `Check` fills `Tool` from the ctx
  (`agentkit.CallingTool`, set by `ToolSet.Call`), and the `Policy` decides with the ctx it was
  checked under, so it can read whom the work is for.
- A **`Grant{Kind, Target}`** is a remembered approval. Whether a stored pattern covers an action is
  the `Grants` store's to decide (`MemGrants`: exact, `"*"` any), and the wider grants a human may
  pick are the policy's to offer (`AskWith(recall, widenings...)`). Target semantics live with the
  consumer's policy, never in the general library.
- An **`Approver`** presents the action out-of-band with the policy's **suggested widenings**, and
  returns approve/deny plus the grant to remember and its recall. A nil Approver = unattended = deny.
- **Two neutral hooks ride the ctx.** `ToolSet.Call` asks the `CallGuard` before a tool runs and
  passes what it produced through the `ResultFilter` afterwards (`agentkit.WithCallGuard`,
  `agentkit.WithResultFilter`, `runtime.WithResultFilter`). The core gives them no meaning; `gate.With`
  installs the name check as the guard, and a consumer installs a filter, nocturn its leak scan.
- **No machinery, no permission.** `Check` on a ctx without `gate.With` (or with a nil Policy) denies
  with `ErrDeniedUnconfigured`: a forgotten install is a wiring mistake and fails closed. Running
  ungated is said out loud: `gate.Open(ctx)`, or `runtime.WithoutGate()`.

**Roles:** the tool author picks which axes a tool checks and supplies the matcher + suggestions; the
consumer's policy classifies each Kind (allow/ask/deny + recall — this is where "reads free, writes
ask" lives); the human approves once/always/widened; the engine's `ToolSet` is the cage. Supervision
scales it: an attended agent runs loose with HITL; an unattended one is caged tight (no human to ask).

---

## Composition

```go
llm := openai.New(baseURL, apiKey, model)
tools, _ := agentkit.NewToolSet(myTools...)          // the cage
policy := gate.PolicyFunc(func(a gate.Action) gate.Ruling {
    switch a.Kind {
    case "notify", "net":
        return gate.AskWith(gate.RecallSession) // ask, remember for the session
    default:
        return gate.Allowed()
    }
})

rt := runtime.New(llm,
    runtime.WithTools(tools),
    runtime.WithGate(policy, gate.NewMemGrants(), myApprover),
    runtime.WithSession(agentkit.WithSystem(...), agentkit.WithTimeout(2*time.Minute)),
)
sess := rt.Session(ctx)   // gated tools + permission machinery on the ctx
```

`runtime` installs the permission machinery on each session's ctx; `gate.With` also installs the
name check as agentkit's `CallGuard`, which `ToolSet.Call` asks before every call. The check rides
the ctx, not a wrapped set, so it reaches every tool call and every sub-agent, whichever set a
session or a sub-agent was handed. What a consumer still brings: a durable
`gate.Grants` store, a real out-of-band `gate.Approver` (push/ntfy), and its effect tools, each
calling `gate.Check` on the target it reaches (`agentkit/example` has a small one).
