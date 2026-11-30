# Conventions

## Patterns held throughout

- **Explicit constants over overloaded zero values, fail closed.** A forgotten field must never
  silently mean "allow / permanent / wildcard". `agent.Strict` and `gate.RecallNever` are the zero
  values on purpose.
- **No backward-compat cruft in greenfield.** Replace the old API and migrate every call site; leave
  no redundant wrappers standing.
- **Ports & adapters.** `agentkit.LLM` / `gate.Approver` are ports; the terminal approver and `hitl`
  are two adapters the runtime cannot tell apart. Compile-time asserts pin it
  (`var _ gate.Approver = (*Broker)(nil)`).
- **Policy-blind core.** Gating is a wrapper on agentkit, never inside it (ADR-11).
- **Immutable sets.** `ToolSet` / `SkillSet` / `agent.Set` are built once, never mutated.
- **Small things over god objects.** Each gated tool owns its own kind constant and target matcher;
  they share the gate model, not a growing struct.
- **Open/closed.** A new capability is a new file plus one registration line, never an edit to a
  switch or a growing struct elsewhere. Where the registrations are:
  - a gate Kind: a `kinds.Spec` beside its constant, one line in `gateKindSpecs`
    (`internal/workspace/policy.go`); in the app one file in `mobile/src/app/core/kinds/` (label,
    question, whether it asks before the tool, where its secret goes), one line in its `index.ts`.
    `kinds.spec.ts` checks it against `gate-kinds.ts`, which `TestGateKinds_AppListCurrent` writes;
  - an inbox source: a source in `internal/view` (its detail named in `InboxDetails`), one `box.Add`
    in `internal/serve/notification.go`; the app's `pastRow` (`features/inbox/inbox.model.ts`) is an
    exhaustive switch over `InboxEntry` without a default, so the compiler names the missing row;
  - a command domain: a file in `internal/serve`, one line in `domains` (`conn.go`) with its
    capability floor; `TestDomains_CoverTheAppProtocol` checks the app's commands have one;
  - a tool: its own package or file, its Kind (above) or `""` in `builtinTools`; the discovery pass
    refuses a built-in tool that is not there. A tool whose Kind has a target declares where its
    call carries it (`gate.WithTargets`), which is how a widget's request reads its targets; a tool
    that only reads says so in the same place (`gate.WithReadOnly`), which is what lets a widget or a
    watch refresh from it;
  - a work item block: a file in `internal/work` (`block_<name>.go`, a `BlockKind`), one line in
    `blockKinds` (`blocks.go`); in the app one component in `mobile/src/app/features/work/blocks/`,
    one line in `WORK_BLOCKS` (`registry.ts`). `TestEveryBuiltinLayoutIsMadeOfKnownBlocks` and the
    app's `blocks.spec.ts` check the built-in layouts against both;
  - a port adapter: `var _ Port = (*Impl)(nil)` beside the type, or where the binary or the workspace
    is composed when the adapter's package does not import the port (`cmd/nocturn/main.go`,
    `internal/workspace/oauth.go`). A constructor returning the port counts as the assert.

  Deliberately closed: the holders of the permission tree (a column each in `permtree.Default`,
  ADR-29), the built-in tools' and the voice column's defaults (`policy.go`, the permission rule),
  and the domains' capability floors. Each is a security decision kept in one place, fail closed.
  No `init()` registers anything (ADR-22). The guards: `internal/archtest` (`go test
  ./internal/archtest`: the layers, where each third-party module may be used, `TestNoInit`,
  `TestPortsAsserted`, `TestSurfacesReachAWorkspaceThroughTheirRoles`) and, for the app,
  `npm run lint:imports` (`mobile/scripts/no-layer-imports.mjs`: `shared/` and `core/` import no
  feature, a feature reaches another only through its entry points, the generated protocol types only
  through `nocturn-protocol.ts`). What breaks a rule today is listed beside the rule with its reason.
- **Functional options** for configuration (`openai.WithEffort`, `runtime.WithGate`).
- **Onion building:** clarify one aspect → cast it in code → prove it stable → then the next layer.
  "Don't touch the lower shell" means *keep it stable*, not *keep dead code*.

## Go style

Use the installed Go skills rather than styling from memory. `cc-skills-golang:golang-how-to` is the
orchestrator — it knows which skills exist and which match a diff. A commit is always a style review,
so its review row applies on top of whatever the subject matter adds:
`cc-skills-golang:golang-code-style`, `cc-skills-golang:golang-naming`, `cc-skills-golang:golang-lint`.

This is not advice: the pre-commit gate denies a commit with unreviewed staged `.go` files
(`.agents/docs/workflow.md`).

## Testing

- **External test package** (`_test`) for the public API; internal (same package name) only for
  unexported things.
- **Fakes over interfaces**: mock `LLM` / `Approver` / `Sender`; HTTP via `httptest`.
- **Blocking things** (approval, streaming) coordinated with goroutines + channels, never `sleep`;
  `-race` runs green.
- **Time-dependent tests via `testing/synctest`** (Go 1.25+, real `time`, fake clock in the bubble) —
  no clock injection. Used in `tools`, `chat`, `auth`, `hitl`, `agent`, `push`, `sandbox`. Production
  clock injection (`agent.Scheduler`) is separate and legitimate.
- Compile-time asserts on every port implementation.

## Documentation

- **Docs state truth, not change.** Fix the wrong sentence in place; never append a paragraph
  narrating what changed.
- If code and docs disagree, the code wins and the doc is wrong (`docs/AGENTS.md`).
- The *why* goes to `ADRS.md` and only there. `.agents/docs/**` is fact plus file pointer.
