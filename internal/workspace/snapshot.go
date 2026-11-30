package workspace

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"

	"log/slog"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/agentkit/runtime"
	"github.com/efuturetoday/nocturn/internal/agent"
	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/kinds"
	"github.com/efuturetoday/nocturn/internal/mail"
	"github.com/efuturetoday/nocturn/internal/mcp"
	"github.com/efuturetoday/nocturn/internal/memory"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/plugin"
	"github.com/efuturetoday/nocturn/internal/profile"
	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/skill"
	"github.com/efuturetoday/nocturn/internal/tools"
	"github.com/efuturetoday/nocturn/internal/widget"
	"github.com/efuturetoday/nocturn/internal/work"
)

// snapshot is everything workspace discovery derives — the agents, skills, plugins and MCP servers
// found on disk, the toolset they add up to, and the per-agent runtimes over it. It is built whole,
// published whole, and never mutated afterwards.
//
// The cut it makes with the rest of Workspace is not "what survives a reload" but the question that
// decides that: WHAT MAY NOT EXIST TWICE. There can only ever be one vault handle on vault.enc, one
// reminder timer per reminder, one chat store on chats/, one knowledge index — so those stay durable
// and are never rebuilt. Two toolsets, two sets of MCP connections are harmless side by side. That is
// exactly why the derived half can be replaced while the previous one is still in use, and why
// reopening the whole workspace cannot: closing first leaves a window with no workspace at all (MCP
// handshakes take seconds), and opening first would put two vaults and two reminder sets on the same
// files.
//
// Nothing here is bound at session start. The root runtime is durable and asks for the CURRENT
// snapshot once per turn, so a skill or an MCP server installed mid-conversation is there in the very
// next message rather than in the next conversation. A turn still works with one fixed set
// throughout — the model is handed a tool list and plans against it, so a tool must not vanish
// between two calls it already decided to make together.
type snapshot struct {
	// tools is every tool the workspace has, for whoever is offered it: the base tools with code_run,
	// the sub-agents, the plugins' and the MCP servers' tools. Nobody is handed it whole; a holder gets
	// its cage of it (Permissions.cage), base and extra being the two halves a cage is built from.
	tools   agentkit.ToolSet
	base    agentkit.ToolSet // the base tools, without code_run: what a cage's code_run may dispatch to
	extra   agentkit.ToolSet // the sub-agents, the plugins' and the MCP servers' tools
	layer   layer            // the permission tree's nodes and defaults for these tools
	skills  agentkit.SkillSet
	agents  agent.Set
	persona string

	// One runtime per declared agent, by name — and these DO stay with the run that started under
	// them. What the run may do is the agent's column of the permission tree, read when a turn starts.
	agentRuntimes map[string]*runtime.Runtime

	plugins []*plugin.Plugin
	// mailbox is the household's mailbox and its ONE kept connection, nil without a mail/mail.json.
	// A pass whose account is unchanged carries the previous one on (Workspace.mailboxFor).
	mailbox *mail.Mailbox
	// definitions are the plugins' widget templates' definitions, by "<plugin>/<template>"
	// (definitions.go): what accepting a template once covers.
	definitions map[string]widget.Definition
	mcp         []MCPStatus
	names       inventoryNames
}

// pass is the shared context of ONE discovery run: where to look, what to bind credentials on, what
// to scan with, and where to report what it skipped.
//
// It exists because every step of a run needs the same five things, and threading them as parameters
// produced two signatures that no longer fit on a line and carried six arguments each. Grouping them
// also says something true: they belong to the run, not to the step — a step that took a different
// dir or a different injector would not be part of the same pass.
type pass struct {
	dir      string
	named    *secretNodes // secrets by alias, for a server that names one
	injector *secret.Injector
	scanner  *secret.Scanner
	diag     *agentkit.Diagnostics
	log      *slog.Logger
	// values are each installed extension's config values, by name: a plugin's settings are among
	// them. granted is the profile fields an extension's own code may be handed, read at each call.
	values  map[string]extension.Values
	granted func(ext string, fields []profile.Field) map[string]any
}

// inventoryNames is what Inventory reports about discovery, carried with the snapshot it describes so
// the two can never be read out of step.
type inventoryNames struct {
	plugins   []string
	skills    []string
	proposals map[string][]TargetProposal
}

// snapshot returns the current derived state. It is read lock-free: a reload publishes a whole new
// snapshot with one atomic store, so a reader either sees all of the old one or all of the new.
func (w *Workspace) snapshot() *snapshot { return w.cur.Load() }

// Reload re-runs discovery and publishes the result.
//
// New sessions get the new toolset, skills and runtimes; sessions already running keep the ones they
// opened with and finish on them (chat.Manager resolves a runtime when a session opens, not when the
// manager is built). Nothing durable is touched — the chat stores, reminders, wakes, vault, voice
// sessions and the knowledge index all carry straight through.
//
// It is single-flight: two devices installing something at once queue rather than interleave, and a
// failed discovery pass leaves the previous one standing untouched, so there is no half-swapped workspace
// to be in.
func (w *Workspace) Reload() error {
	w.reloadMu.Lock()
	defer w.reloadMu.Unlock()

	next, err := discover(w.durable())
	if err != nil {
		return err
	}
	// The tree takes the new nodes first: a turn that starts between the two lines finds its tools
	// decided, and a tool that is gone decides nothing.
	w.perms.setLayer(next.layer)
	old := w.cur.Swap(next)
	// A template that changed while nothing ran (an update, a removal) is held to its new request
	// before any widget made from it runs again.
	w.syncDefinitions()
	if old == nil {
		return nil // the first snapshot, published by Open: nothing to retire, nothing to restart
	}
	w.retire(old)
	if old.mailbox != nil && old.mailbox != next.mailbox {
		// Set up again, edited or removed: a turn still holding the old tools is told the mailbox is
		// closed rather than reaching an account the owner has changed.
		old.mailbox.Close()
	}
	w.restartScheduler()
	w.notePending()
	return nil
}

// retire parks a superseded snapshot's plugins for Close to release. See Workspace.retired for why
// they are not closed here.
func (w *Workspace) retire(old *snapshot) { w.retirePlugins(old.plugins) }

// retirePlugins parks plugins for Close to release.
//
// A pass that fails AFTER installPlugins has already compiled its guests, and returns without ever
// producing a snapshot for anything to retire — so those wazero engines would be held until the
// process ended, one set per failed reload. Parking them here is what makes the failure path cost the
// same as the success path: a reload that does not take publishes nothing and keeps nothing.
func (w *Workspace) retirePlugins(ps []*plugin.Plugin) {
	if len(ps) == 0 {
		return
	}
	w.retiredMu.Lock()
	w.retired = append(w.retired, ps...)
	w.retiredMu.Unlock()
}

// durable is what a discovery pass may use of the workspace: the half Open builds once and a reload
// never rebuilds (ADR-15). discover takes it by value and cannot reach the rest of Workspace, so the
// cut is checked by the compiler instead of kept by a comment. The two durable things a pass changes,
// it changes on purpose and by name: the credential stack it reconciles (sec.reconcile, idempotent)
// and the compiled plugins of a pass that fails, parked through retire.
type durable struct {
	name, dir string
	llm       agentkit.LLM
	mem       *memory.Store
	baseTools []agentkit.Tool // shared by every pass: cloned before anything is appended
	sec       workspaceSecrets
	named     *secretNodes
	kinds     *kinds.Registry
	perms     *Permissions
	approver  gate.Approver
	media     []agentkit.Option // how a session loads images; empty when the workspace keeps none
	work      *work.Store       // the work items, which an agent's prompt names its own of
	log       *slog.Logger
	retire    func([]*plugin.Plugin)
	// mailbox is the mailbox for an account: the current one when it is unchanged (mailboxFor).
	mailbox   func(mail.Account) *mail.Mailbox
	granted   func(ext string, fields []profile.Field) map[string]any
	household *profile.Store
	// cage is a holder's cage of the CURRENT snapshot, for the tools a pass builds that look one up
	// when they run (a sub-agent, an agent run's turn).
	cage func(permtree.Holder) (agentkit.ToolSet, error)
}

// durable hands a discovery pass the durable half.
func (w *Workspace) durable() durable {
	return durable{
		name: w.name, dir: w.dir, llm: w.llm, mem: w.mem, baseTools: w.baseTools, sec: w.sec, named: w.named,
		kinds: w.kinds, perms: w.perms, approver: w.approver, media: w.media, work: w.work, log: w.log, retire: w.retirePlugins,
		mailbox: w.mailboxFor, cage: w.cage, granted: w.grantedProfile, household: w.household,
	}
}

// path joins sub onto the workspace directory.
func (d durable) path(sub string) string { return filepath.Join(d.dir, sub) }

// discover runs discovery and builds everything derived from it. It reads the durable half and
// returns a snapshot; the caller publishes it.
func discover(w durable) (snap *snapshot, err error) {
	// One diagnostics collector drains every kind's discovery — agents, skills, plugins, MCP all feed
	// their skipped/shadowed items here, and it is logged once below. A malformed item is skipped
	// (fail-closed: its authority is simply absent), never fatal.
	var diag agentkit.Diagnostics
	p := pass{dir: w.dir, named: w.named, injector: w.sec.injector, scanner: w.sec.scanner, diag: &diag, log: w.log,
		granted: w.granted}

	agents := agent.Discover(w.path("agents"), &diag)

	// The declared servers, read ONCE per pass and used three times — for the declarations below, for
	// the bindings, and for the handshakes. Reading the folder again per use let an mcp.json edited in
	// between produce a connection whose bearer was derived from the other state, which shows up as a
	// server that handshakes unauthenticated until the next reload.
	mcpServers := mcp.Discover(w.path(extension.Dir), &diag).All()

	// ONE walk over the extensions tree: what each folder carries, what it declares, what has been
	// configured for it. Everything below reads its own payload out of the same folders — a SKILL.md
	// for the prompt, a plugin.json for the sandbox, an mcp.json for the dial — so a folder that
	// carries several is one installed thing rather than three that happen to share a name.
	installed := discoverExtensions(w.path(extension.Dir), mcpServers, &diag)
	p.values = map[string]extension.Values{}
	for _, e := range installed {
		p.values[e.Name] = e.Values
	}

	// Skills: load the workspace's extensions tree into an agentkit.SkillSet. agentkit surfaces the
	// catalog (system prompt) and skill_load per top-level session; skill_read (for a skill's bundled
	// files) joins the base tools, so it flows into the cages like the file tools. An invalid skill is
	// skipped inside Load with a logged warning — never blocks the workspace.
	//
	// This and the mailbox's tools are the only base tools discovery decides, which is why baseTools is
	// durable and only these are appended: everything else in it belongs to an object that must not
	// exist twice.
	// One walk covers every skill, including the one an extension carries beside its code: they are
	// in the same tree, so there is no second fold and no name to shadow.
	skills, skillDirs := skill.Discover(w.path(extension.Dir), &diag)
	baseTools := slices.Clone(w.baseTools)
	if len(skillDirs) > 0 {
		readTool, err := skill.ReadTool(skillDirs)
		if err != nil {
			return nil, fmt.Errorf("workspace %q: skill_read: %w", w.name, err)
		}
		baseTools = append(baseTools, readTool)
	}
	// The mailbox, offered only when mail/mail.json names one. It is NOT an extension — nothing is
	// installed, there is no artifact, and a workspace has exactly one — but it has a folder for the
	// same reason an extension does: a secret shard is keyed by its path, so the passwords can only
	// belong to the mailbox if the mailbox has a place of its own. A locked vault means the tools
	// exist and say what is missing, which is better than a mailbox that silently is not there. A new
	// mailbox opens nothing until its first call, so a pass that fails after this drops it unused.
	acct, hasMail, err := mail.LoadAccount(w.path(filepath.Join(mail.Dir, mail.ConfigFile)))
	if err != nil {
		return nil, fmt.Errorf("workspace %q: %w", w.name, err)
	}
	var mailbox *mail.Mailbox
	if hasMail {
		mailbox = w.mailbox(acct)
		mailTools, err := mailbox.Tools()
		if err != nil {
			return nil, fmt.Errorf("workspace %q: mail tools: %w", w.name, err)
		}
		baseTools = append(baseTools, mailTools...)
	}
	base, err := agentkit.NewToolSet(baseTools...)
	if err != nil {
		return nil, fmt.Errorf("workspace %q: toolset: %w", w.name, err)
	}

	// Every tool is a node of the permission tree: the base tools and code_run by name, a sub-agent,
	// a plugin's and an MCP server's tools under their own source.
	nodes := newLayerBuilder(w.kinds)
	for _, name := range toolNames(base) {
		nodes.builtin(name)
		if t, ok := base[name].(gate.Targeted); ok {
			nodes.targeted(name, t.TargetArgs())
		}
		if gate.IsReadOnly(base[name]) {
			nodes.readOnly(name)
		}
	}
	nodes.builtin(tools.CodeRunTool)
	nodes.builtin("skill_load") // agentkit adds it to every session that has skills
	nodes.profileNodes()

	// A fresh map every time. installPlugins and installMCP below fold their tools in by writing to
	// it, so handing on the previous pass's set would have two snapshots writing one map.
	toolset, err := tools.Compose(base, true)
	if err != nil {
		return nil, fmt.Errorf("workspace %q: toolset: %w", w.name, err)
	}
	extra := agentkit.ToolSet{}
	for _, a := range agents.All() {
		t, err := subAgentTool(a, w.llm, w.mem, w.cage)
		if err != nil {
			return nil, fmt.Errorf("workspace %q: agent %q: %w", w.name, a.Name, err)
		}
		if _, dup := toolset[a.Name]; dup {
			return nil, fmt.Errorf("workspace %q: agent %q collides with a tool of that name", w.name, a.Name)
		}
		toolset[a.Name], extra[a.Name] = t, t
		nodes.subAgent(a.Name)
	}

	// Discover + install plugins as top-level tools, each caged to a subset of the base tools and
	// gated exactly like the model's own calls.
	proposals := map[string][]TargetProposal{}
	plugins, err := p.installPlugins(base, toolset, extra, nodes, proposals)
	if err != nil {
		return nil, fmt.Errorf("workspace %q: plugins: %w", w.name, err)
	}

	// The guests are compiled now. Everything below can still fail, and a pass that fails produces no
	// snapshot — so nothing would ever retire them. Park them on the way out instead.
	defer func() {
		if snap == nil {
			w.retire(plugins)
		}
	}()

	// The credential wiring that DEPENDS ON DISCOVERY is re-run here, and it belongs here for a reason
	// that only shows up on the second pass: a server added while the daemon runs has a shard nobody
	// has read and an OAuth source nobody has registered. Leaving these in the durable half is what
	// made "add an MCP server from the phone, authorize it, use it" impossible without a restart —
	// the token was stored and the injector had no resolver that could find it.
	//
	// Both are idempotent by construction: the resolution store is rebuilt and swapped, and
	// SetResolver replaces by name. It runs BEFORE bindExtensions, and the order matters: SetOwned
	// keeps the resolver of every secret that stays bound, so a refreshing OAuth source registered
	// here survives the rebind instead of being replaced by a static read of the stored token.
	w.sec.reconcile(w.dir, w.name, w.log)

	// One runtime per declared agent: its column of the tree, its gate, its prompt. The agent
	// manager's resolver maps a run to its owner's runtime via the persisted Meta.Agent; a run whose
	// agent was deleted resolves to readOnly (no tools) so its transcript still opens but it cannot act.
	agentRuntimes := make(map[string]*runtime.Runtime, len(agents.All()))
	for _, a := range agents.All() {
		agentRuntimes[a.Name] = w.agentRuntime(a)
	}

	// Every kind's declared credentials are bound here, in one step, from one shape: a skill's
	// manifest.json, a plugin's plugin.json and an MCP server's mcp.json all reduce to extension.Decl
	// first.
	//
	// It comes after everything that can FAIL, and that ordering is the guarantee: the injector is
	// durable while a pass is not, so a pass that dies must not have touched it. What follows below —
	// the MCP handshakes, the persona — cannot fail the pass, and the handshakes need their bindings
	// already in place, which is why this is here rather than at the very end of the function.
	p.bindExtensions(installed)
	// Their credentials are secret nodes: the injector asks the tree before one rides, so the nodes
	// and an installed extension's own Allow have to be there before the handshakes below use them.
	w.named.setExtensions(installed)

	// Discover + connect the remote MCP servers declared in <dir>/mcp/*.json and fold their tools in
	// (as <server>_<tool>), each gated on the net host-allowlist like http_read/http_write (ADR-9).
	mcpStatus := p.installMCP(toolset, extra, nodes, mcpServers, publishedTargets(installed), proposals)
	treeLayer, err := nodes.build()
	if err != nil {
		// Only a tool the permission rule does not know gets here, which is a build of nocturn that
		// added a tool and not its default: refusing is the one safe reading.
		return nil, fmt.Errorf("workspace %q: %w", w.name, err)
	}

	// The persona is resolved per discovery pass, not once per process. The rule it answers to is that the
	// assistant's identity must not shift MID-TURN, and the turn boundary already guarantees that: the
	// root runtime reads this snapshot when a turn starts and works with it throughout. Resolving it
	// here is what makes editing PERSONA.md take effect on the next turn instead of the next restart.
	persona := resolvePersona(w.dir, w.log)

	// The names come from the SKILL SET, not from skillDirs: a skill a plugin bundled is in the set
	// and therefore in front of the model, but has no folder of its own under extensions/ — reporting
	// the folders would show a workspace with fewer skills than the prompt actually carries.
	names := inventoryNames{plugins: pluginNames(plugins), skills: slices.Sorted(maps.Keys(skills)), proposals: proposals}

	// Every kind's discovery skips (bad agent/skill/plugin/server) drained through the one collector,
	// logged uniformly here — a single place an operator scans for what did NOT load and why.
	for _, d := range diag.All() {
		w.log.With("component", "discovery").Warn("skipped", "subject", d.Subject, "detail", d.Message)
	}

	// One readiness line stating what was discovered — so an operator sees the assembled stack at a
	// glance instead of inferring it from behavior. Logged on every pass, because a reload is
	// exactly the moment somebody wants to know what the workspace can do now.
	w.log.With("component", "workspace").Info("workspace assembled",
		"agents", len(agents.All()), "skills", len(names.skills), "plugins", len(names.plugins),
		"mcp", len(mcpStatus), "tools", len(toolset), "skipped", diag.Len())

	return &snapshot{
		tools:         toolset,
		base:          base,
		extra:         extra,
		layer:         treeLayer,
		skills:        skills,
		agents:        agents,
		persona:       persona,
		agentRuntimes: agentRuntimes,
		plugins:       plugins,
		mailbox:       mailbox,
		definitions:   definitionsOf(plugins, w.log.With("component", "widget").Warn),
		mcp:           mcpStatus,
		names:         names,
	}, nil
}
