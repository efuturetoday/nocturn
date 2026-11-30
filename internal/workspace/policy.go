package workspace

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/imagegen"
	"github.com/efuturetoday/nocturn/internal/kinds"
	"github.com/efuturetoday/nocturn/internal/mail"
	"github.com/efuturetoday/nocturn/internal/memory"
	"github.com/efuturetoday/nocturn/internal/netgate"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/profile"
	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/show"
	"github.com/efuturetoday/nocturn/internal/ssh"
	"github.com/efuturetoday/nocturn/internal/sshgate"
	"github.com/efuturetoday/nocturn/internal/tools"
	"github.com/efuturetoday/nocturn/internal/widget"
	"github.com/efuturetoday/nocturn/internal/work"
)

// This file is the workspace permission rule: which tool is which node of the permission tree, what
// every node's default is, and how a gate check becomes a decision of the tree. It is its own file on
// purpose — it is the rule .agents/docs/permissions.md describes, and tightening it is a deliberate
// change rather than a bugfix, so it should not have to be found underneath something else. The
// stored half (permissions.json, the answers) is permissions.go.

// gateKindSpecs lists every Kind this workspace's tools check. A new Kind is a kinds.Spec beside its
// constant and one line here. A Kind's Spec gives the defaults of every tool governed by it (the
// attended rule is the chat's, the unattended rule what accepting an agent's request grants), and its
// Target the target type of those tools.
func gateKindSpecs() []kinds.Spec {
	return []kinds.Spec{
		netgate.Spec,
		tools.FileSpec,
		tools.ReadSpec,
		tools.NotifySpec,
		secret.UseSpec,
		work.Spec,
		work.CollectionSpec,
		work.RestoreSpec,
		mail.SendSpec,
		memory.Spec,
		imagegen.Spec,
		sshgate.Spec,
		sshgate.HostKeySpec,
		profile.Spec,
		widget.ToolSpec,
	}
}

// builtinTools is every built-in tool there can be, with the Kind it is governed by: the Kind it
// checks with a target the model chooses, or a Kind whose spec gives its defaults; "" is a tool
// decided by its name alone. A built-in tool missing here fails the discovery pass (a test walks the
// base tools), so a new tool cannot slip in with a default nobody chose.
var builtinTools = decidedByName(map[string]string{
	"http_read":   netgate.Kind,
	"http_write":  netgate.Kind,
	"dns_resolve": netgate.Kind,
	"ping":        netgate.Kind,

	"file_read":   "",
	"file_list":   "",
	"file_stat":   "",
	"file_search": "",
	"file_write":  tools.FileKind,
	"file_remove": tools.FileKind,
	"file_move":   tools.FileKind,

	"notify": tools.NotifyKind,

	work.ToolCreate:           work.GateKind,
	work.ToolUpdate:           work.GateKind,
	work.ToolList:             "",
	work.ToolHistory:          "",
	work.ToolRestore:          work.RestoreKind,
	work.ToolRemind:           work.GateKind,
	work.ToolRemindList:       "",
	work.ToolCollectionList:   "",
	work.ToolCollectionCreate: work.CollectionKind,

	"memory_write": memory.Kind,
	"memory_read":  "",

	mail.SendTool:           mail.SendKind,
	mail.AttachmentSaveTool: tools.FileKind,

	ssh.ExecTool:  sshgate.Kind,
	"mail_list":   "",
	"mail_search": "",
	"mail_read":   "",

	imagegen.GenerateTool: imagegen.Kind,
	imagegen.EditTool:     imagegen.Kind,

	profile.GetTool: "",
	profile.SetTool: profile.Kind,

	widget.CreateTool:      widget.ToolKind,
	widget.UpdateTool:      widget.ToolKind,
	widget.DeleteTool:      widget.ToolKind,
	widget.WatchCreateTool: widget.ToolKind,
	widget.WatchUpdateTool: widget.ToolKind,
	widget.WatchDeleteTool: widget.ToolKind,

	"time_now":         "",
	"wake":             "",
	"knowledge_search": "",
	"whoami":           "",
	toolSecretList:     "",
	"skill_read":       "",
	"skill_load":       "",
	tools.CodeRunTool:  "",
}, show.Names()...)

// decidedByName adds tools to a table of built-in tools as decided by their names alone. The show
// tools come in this way, so a new kind of block is no line here (ADR-33).
func decidedByName(table map[string]string, names ...string) map[string]string {
	for _, n := range names {
		table[n] = ""
	}
	return table
}

// voiceTools is what a spoken session has by default: read-only or self-addressed tools, nothing that
// changes the world outside this workspace. A speaker in a room takes instructions from whoever is
// audible — the household, a guest, a television — none of them authenticated, so the boundary is
// drawn by absence: every other tool is Off in the voice column, not offered, and cannot be named or
// talked around. The network tools ask, on the phone and never remembered, so a spoken session cannot
// reach a host nobody approved. Widening this is a security decision; the owner can set a voice cell
// in the tree.
var voiceTools = map[string]permtree.Cell{
	"file_list":         permtree.Allow,
	"file_read":         permtree.Allow,
	"file_search":       permtree.Allow,
	"file_stat":         permtree.Allow,
	"http_read":         permtree.Ask,
	"dns_resolve":       permtree.Ask,
	"ping":              permtree.Ask,
	work.ToolRemind:     permtree.Allow,
	work.ToolRemindList: permtree.Allow,
	work.ToolCreate:     permtree.Allow,
	work.ToolList:       permtree.Allow,
	"skill_read":        permtree.Allow,
	"time_now":          permtree.Allow,
	"notify":            permtree.Allow,
	"memory_read":       permtree.Allow,
	"knowledge_search":  permtree.Allow,
	"whoami":            permtree.Allow,
}

// GateKinds lists the registered Kinds, sorted. Clients translate them into words; the docs have a
// page for each.
func (w *Workspace) GateKinds() []string { return w.kinds.Kinds() }

// toolNode is what the tree knows of one tool of the toolset: its node, the target type of its node
// and the Kind whose check carries that target (a built-in tool's Kind; a plugin's or an MCP tool's own
// name, under which its mapped targets are checked); for an MCP server's tool, the host of its server.
type toolNode struct {
	id     string
	target permtree.TargetType
	kind   string
	host   string
	// confirms are the Kinds the tool also checks as confirmations (kinds.Spec.Confirms).
	confirms []string
	// mapping reads the tool's targets out of a call's arguments (extension.Target): a foreign
	// tool's mapping, or a built-in tool's own declaration (gate.Targeted) under its Kind's target
	// type; zero for a tool without one.
	mapping extension.Target
	// readOnly: the tool declares that it only reads (a built-in's gate.ReadOnly, a plugin's
	// readOnly, an MCP server's readOnlyHint), so a widget's or a watch's source may be it.
	readOnly bool
}

// layer is the half of the tree that discovery decides: the nodes the workspace has, their defaults,
// and which tool is which node. A snapshot carries it; the stored rules lie over it.
type layer struct {
	nodes    []permtree.Node
	defaults permtree.Defaults
	tools    map[string]toolNode
}

// defaultLayer is the tree's default layer: one row per node for the chat, agent, remote and voice
// columns, and per installed plugin the column of its own code.
type defaultLayer struct {
	table permtree.Table
	ext   map[permtree.Holder][]permtree.Rule
}

var _ permtree.Defaults = defaultLayer{}

// Defaults returns h's default rules.
func (d defaultLayer) Defaults(h permtree.Holder) []permtree.Rule {
	if rs, ok := d.ext[h]; ok {
		return rs
	}
	return d.table.Defaults(h)
}

// layerBuilder collects the nodes of one discovery pass and their defaults.
type layerBuilder struct {
	kinds *kinds.Registry
	l     layer
	table permtree.Table
	ext   map[permtree.Holder][]permtree.Rule
	errs  []error
}

func newLayerBuilder(k *kinds.Registry) *layerBuilder {
	return &layerBuilder{kinds: k, l: layer{tools: map[string]toolNode{}}, ext: map[permtree.Holder][]permtree.Rule{}}
}

// builtin adds a built-in tool. A tool builtinTools does not know is refused: it would be a node
// whose default nobody chose.
func (b *layerBuilder) builtin(name string) {
	kind, ok := builtinTools[name]
	if !ok {
		b.errs = append(b.errs, fmt.Errorf("built-in tool %q is not in the permission rule (builtinTools)", name))
		return
	}
	id := permtree.GroupBuiltin + "/" + name
	if kind == "" {
		b.add(name, toolNode{id: id}, permtree.Default{Node: id, Chat: permtree.Allow, Agent: permtree.Off, Remote: permtree.Off, Voice: voiceCell(name)})
		return
	}
	spec, ok := b.kinds.Spec(kind)
	if !ok {
		b.errs = append(b.errs, fmt.Errorf("built-in tool %q is governed by %q, which is not registered", name, kind))
		return
	}
	tt := permtree.TargetType(spec.Target)
	if err := tt.Validate(); err != nil {
		b.errs = append(b.errs, fmt.Errorf("kind %q: %w", kind, err))
		return
	}
	if tt == "" {
		// A Kind without a target the caller chooses: the node decides, as for a tool's name.
		d := permtree.FromSpec(id, "", spec)
		d.Voice = voiceCell(name)
		b.add(name, toolNode{id: id}, d)
		return
	}
	// A Kind's Allow is meant for every target, so the chat's default sits on "*", written out; Allow
	// on the tool's own node would cover none (permtree, open point 1). The voice cell sits on the
	// node, where Ask and Off reach every target. An agent and a remote device have no default here
	// at all, which is Off: a default Off would also beat the Ask the owner sets on the node for
	// them (permtree, open point 3), and accepting an agent's request could never let it ask.
	d := permtree.FromSpec(id, "*", spec)
	d.Agent, d.Remote, d.Voice = permtree.Unset, permtree.Unset, permtree.Unset
	b.add(name, toolNode{id: id, target: tt, kind: kind, confirms: spec.Confirms}, d)
	if c := voiceCell(name); c != permtree.Off {
		b.table = append(b.table, permtree.Default{Node: id, Voice: c}) // and Off by having none, as above
	}
}

// subAgent adds the tool that delegates to a declared agent. Calling it is the chat's decision; what
// the agent then does is decided in the agent's own column.
func (b *layerBuilder) subAgent(name string) {
	id := permtree.GroupBuiltin + "/" + name
	b.add(name, toolNode{id: id}, permtree.Default{Node: id, Chat: permtree.Allow, Agent: permtree.Off, Remote: permtree.Off, Voice: permtree.Off})
}

// ChatDefault is the cell a chat holds at a tool an extension brings, before the owner changes it: a
// plugin's tool is the chat's, as its own tools are; an MCP server's asks, unless the server marks it
// read-only; anything else brings no tool and holds Off. The default layer gives exactly this
// (plugin, mcpTool), and the catalog says it before an install (view.Entry), so the review shows
// what installing will give.
func ChatDefault(p extension.Payload, readOnly bool) permtree.Cell {
	switch {
	case p == extension.PayloadPlugin, p == extension.PayloadMCP && readOnly:
		return permtree.Allow
	case p == extension.PayloadMCP:
		return permtree.Ask
	}
	return permtree.Off
}

// plugin adds one tool of a plugin. A chat has it, as it had its name before the tree. A tool whose
// manifest maps a target has that target type, and the chat's Allow sits on "*", written out, where
// the owner can narrow it to the targets it should reach (foreignTool).
func (b *layerBuilder) plugin(pluginName, toolName, exposed string, target permtree.TargetType, readOnly bool) {
	id := permtree.GroupPlugin + "/" + pluginName + "/" + toolName
	chat := ChatDefault(extension.PayloadPlugin, readOnly)
	if target != "" {
		b.foreignTool(exposed, toolNode{id: id, readOnly: readOnly}, target, chat)
		return
	}
	b.add(exposed, toolNode{id: id, readOnly: readOnly}, permtree.Default{Node: id, Chat: chat, Agent: permtree.Off, Remote: permtree.Off, Voice: permtree.Off})
}

// foreignTool adds a plugin's or an MCP server's tool that has a target mapping. Its targets are read
// out of the call's arguments host-side and checked under the tool's own name (extension.Target.Check),
// so the tool's own name is the Kind its node is decided by with a target. The chat's default sits on
// "*", as a Kind's does for a built-in tool: Allow on the node would cover no target. An agent, a
// remote device and voice have no default row at all, which reads as Off and lets an owner's Ask on
// the node reach them (permtree, open point 3).
func (b *layerBuilder) foreignTool(exposed string, tn toolNode, target permtree.TargetType, chat permtree.Cell) {
	if err := target.Validate(); err != nil {
		b.errs = append(b.errs, fmt.Errorf("tool %q: %w", exposed, err))
		return
	}
	tn.target, tn.kind = target, exposed
	b.add(exposed, tn, permtree.Default{Node: tn.id, Target: "*", Chat: chat})
}

// pluginUses gives a plugin's own code its column: Allow on every base tool its manifest uses, every
// target included, as installing it consented to. A plugin that declares the hosts its code reaches
// gets Allow on exactly those for each used tool whose target is a host, and nothing else on the
// network. What the code then does must also pass the column of the holder it works for
// (Permissions.Decide), so this bounds a plugin and never widens a chat.
func (b *layerBuilder) pluginUses(pluginName string, used, hosts []string) {
	h := permtree.Extension(pluginName)
	b.ext[h] = []permtree.Rule{} // a plugin that uses nothing has a column of nothing, not the table's
	for _, name := range used {
		tn, ok := b.l.tools[name]
		if !ok {
			continue
		}
		r := permtree.Rule{Node: tn.id, Holder: h, Cell: permtree.Allow, Source: permtree.SourceDefault}
		switch {
		case tn.target == permtree.Host && len(hosts) > 0:
			for _, host := range hosts {
				r.Target = host
				b.ext[h] = append(b.ext[h], r)
			}
			continue
		case tn.target != "":
			r.Target = "*"
		}
		b.ext[h] = append(b.ext[h], r)
	}
}

// pluginProfile names in a plugin's own column the profile fields its manifest declares, Off until
// the owner grants one (GrantProfile). Off is what nothing would say too; named, the fields are what
// its column reaches, so a view offers the grant there and nowhere else. Called after pluginUses.
func (b *layerBuilder) pluginProfile(pluginName string, fields []profile.Field) {
	h := permtree.Extension(pluginName)
	for _, f := range fields {
		b.ext[h] = append(b.ext[h], permtree.Rule{Node: profileNode(f), Holder: h, Cell: permtree.Off, Source: permtree.SourceDefault})
	}
}

// mcpTool adds one tool of an MCP server whose connection reaches host. It asks in a chat, unless the
// server marks it read-only (annotations.readOnlyHint): then the chat's default is Allow. The hint is
// the server's claim, so it picks a default, shown as one, and nothing more: it never reaches an
// agent, a remote device or voice, and the owner's rules lie over it. A tool with a target mapping
// has that target type (foreignTool), its default on "*".
func (b *layerBuilder) mcpTool(server, host, exposed string, target permtree.TargetType, readOnly bool) {
	remote := strings.TrimPrefix(exposed, server+"_")
	id := permtree.GroupMCP + "/" + server + "/" + remote
	chat := ChatDefault(extension.PayloadMCP, readOnly)
	if target != "" {
		b.foreignTool(exposed, toolNode{id: id, host: host, readOnly: readOnly}, target, chat)
		return
	}
	b.add(exposed, toolNode{id: id, host: host, readOnly: readOnly}, permtree.Default{Node: id, Chat: chat, Agent: permtree.Off, Remote: permtree.Off, Voice: permtree.Off})
}

// profileNodes adds a node per field of the household profile (profile/<field>). Nobody has one by
// default: an extension's own code is handed a field only where the owner allowed it in its column
// (profile.go), and the assistant reaches the profile through profile_get and profile_set.
func (b *layerBuilder) profileNodes() {
	for _, f := range profile.Fields {
		b.l.nodes = append(b.l.nodes, permtree.Node{ID: profileNode(f)})
	}
}

// profileNode is a profile field's node.
func profileNode(f profile.Field) string { return permtree.GroupProfile + "/" + string(f) }

// mapped records the target mapping of a foreign tool already added, so what a widget's or a
// watch's request calls can be read for its targets the way the tool reads them (standing.go).
func (b *layerBuilder) mapped(name string, t extension.Target) {
	if tn, ok := b.l.tools[name]; ok && t.Mapped() {
		tn.mapping = t
		b.l.tools[name] = tn
	}
}

// readOnly records that a built-in tool already added declares that it only reads (gate.ReadOnly).
func (b *layerBuilder) readOnly(name string) {
	if tn, ok := b.l.tools[name]; ok {
		tn.readOnly = true
		b.l.tools[name] = tn
	}
}

// targeted records where a built-in tool already added carries its targets (gate.Targeted), read
// with its Kind's target type: a widget's or a watch's request reads them as a foreign tool's mapping.
// A declaration the tool's node cannot take (a Kind without a target) fails the pass.
func (b *layerBuilder) targeted(name string, args []string) {
	tn, ok := b.l.tools[name]
	if !ok {
		return
	}
	t := extension.Target{Type: tn.target, Args: args}
	if err := t.Validate(); err != nil {
		b.errs = append(b.errs, fmt.Errorf("built-in tool %q declares its targets: %w", name, err))
		return
	}
	tn.mapping = t
	b.l.tools[name] = tn
}

func (b *layerBuilder) add(name string, tn toolNode, d permtree.Default) {
	if _, dup := b.l.tools[name]; dup {
		b.errs = append(b.errs, fmt.Errorf("tool %q given twice", name))
		return
	}
	b.l.tools[name] = tn
	b.l.nodes = append(b.l.nodes, permtree.Node{ID: tn.id, Target: tn.target})
	b.table = append(b.table, d)
}

// build finishes the layer; a node the tree refuses fails the pass.
func (b *layerBuilder) build() (layer, error) {
	if err := errors.Join(b.errs...); err != nil {
		return layer{}, err
	}
	b.l.defaults = defaultLayer{table: b.table, ext: b.ext}
	if _, err := permtree.New(b.l.nodes, nil, b.l.defaults); err != nil {
		return layer{}, fmt.Errorf("permission tree: %w", err)
	}
	return b.l, nil
}

// voiceCell is a built-in tool's default in the voice column: Off unless voiceTools names it.
func voiceCell(name string) permtree.Cell {
	if c, ok := voiceTools[name]; ok {
		return c
	}
	return permtree.Off
}

// acceptedRule is the rule an agent gets for a built-in tool it requested, once accepted: the
// unattended rule of the tool's Kind, Ask where an unwatched run asked, Allow where it allowed. A
// tool decided by its name alone ran free unattended, so it is Allow. The Allow of a tool with a
// target type sits on "*": the agent was accepted for the tool with every target, as the Kind allowed.
func acceptedRule(k *kinds.Registry, agentName, tool string, src permtree.Source) permtree.Rule {
	r := permtree.Rule{Node: permtree.GroupBuiltin + "/" + tool, Holder: permtree.Agent(agentName), Cell: permtree.Allow, Source: src}
	spec, ok := k.Spec(builtinTools[tool])
	switch {
	case !ok:
	case spec.Unattended == kinds.Ask:
		r.Cell = permtree.Ask
	case spec.Target != "":
		r.Target = "*"
	}
	return r
}

// Decide is the gate's policy: the cell the tree gives the holder on ctx for the calling tool and
// its target. A check without a holder, from a tool that is no node, or of a Kind the tool's node is
// not decided by is refused, loudly: each is wiring, never a decision.
//
// A tool's name check decides a tool without a target type; for a tool with one it only asks whether
// the holder has the tool at all, and the check the tool makes with its target decides. Under an
// extension's own code both columns must pass, the extension's and the holder's.
func (p *Permissions) Decide(ctx context.Context, a gate.Action) gate.Ruling {
	st := p.cur.Load()
	lg := p.log.With("tool", a.Tool, "kind", a.Kind, "target", a.Target)
	if st.tree == nil {
		lg.ErrorContext(ctx, "permission denied: "+permissionsFile+" cannot be read, nothing is allowed", "err", st.broken)
		return gate.Denied()
	}
	h, ok := permtree.HolderOf(ctx)
	if !ok {
		lg.ErrorContext(ctx, "permission denied: no holder on the call, nobody to decide for")
		return gate.Denied()
	}
	if a.Kind == secret.UseKind {
		return p.decideSecret(ctx, st.tree, h, a) // a secret's own node decides, whichever tool sends it
	}
	if a.Kind == tools.ReadKind {
		return p.decideRead(ctx, st, h, a) // file_read's node decides, whichever tool reads
	}
	tn, ok := st.tools[a.Tool]
	if !ok {
		lg.ErrorContext(ctx, "permission denied: the tool is no node of the permission tree", "holder", h)
		return gate.Denied()
	}
	now := time.Now()
	if slices.Contains(tn.confirms, a.Kind) {
		return p.confirm(ctx, st.tree, h, tn, now)
	}
	cell := p.cell(ctx, st.tree, h, tn, a, now)
	extAllows := true
	if ext, ok := permtree.ExtensionOf(ctx); ok {
		ce := p.cell(ctx, st.tree, ext, tn, a, now)
		extAllows = ce == permtree.Allow
		cell = min(cell, ce) // Off < Ask < Allow: the stricter of the two
	}
	switch cell {
	case permtree.Allow:
		return gate.Allowed()
	case permtree.Ask:
		return p.ask(st.tree, h, tn, a, extAllows, now)
	default:
		return gate.Denied()
	}
}

// decideRead is the ruling on a read of a workspace file another tool makes for the model
// (tools.ReadKind, a mail's attachment): the cell file_read has for the holder, and for the
// extension whose code calls, at the path. Allow lets it read, Off refuses, and Ask asks without
// anything to remember, since a remembered answer would be one about file_read the person was not
// asked. A check without a path is wiring, never a decision.
func (p *Permissions) decideRead(ctx context.Context, st *treeState, h permtree.Holder, a gate.Action) gate.Ruling {
	tn, ok := st.tools[tools.ReadTool]
	if !ok || a.Target == "" {
		p.log.ErrorContext(ctx, "permission denied: a read check without "+tools.ReadTool+" or without a path", "tool", a.Tool, "target", a.Target)
		return gate.Denied()
	}
	now := time.Now()
	read := func(h permtree.Holder) permtree.Cell {
		if tn.target == "" {
			return st.tree.Decide(h, tn.id, nil, now)
		}
		return st.tree.Decide(h, tn.id, []string{a.Target}, now)
	}
	cell := read(h)
	if ext, ok := permtree.ExtensionOf(ctx); ok {
		cell = min(cell, read(ext))
	}
	switch cell {
	case permtree.Allow:
		return gate.Allowed()
	case permtree.Ask:
		return gate.AskWith(gate.RecallNever)
	default:
		return gate.Denied()
	}
}

// confirm is the ruling on a confirmation the tool's Kind declares (kinds.Spec.Confirms), such as
// trusting a host's key: asked every time of a holder that has the tool, its extension's column
// too, and never remembered in the tree. A holder without the tool is never asked.
func (p *Permissions) confirm(ctx context.Context, t *permtree.Tree, h permtree.Holder, tn toolNode, now time.Time) gate.Ruling {
	if !t.Offers(h, tn.id, now) {
		return gate.Denied()
	}
	if ext, ok := permtree.ExtensionOf(ctx); ok && !t.Offers(ext, tn.id, now) {
		return gate.Denied()
	}
	return gate.AskWith(gate.RecallNever)
}

// cell is one column's cell for a check.
func (p *Permissions) cell(ctx context.Context, t *permtree.Tree, h permtree.Holder, tn toolNode, a gate.Action, now time.Time) permtree.Cell {
	if a.Kind == a.Tool && a.Target == "" {
		if tn.target == "" {
			return t.Decide(h, tn.id, nil, now)
		}
		if t.Offers(h, tn.id, now) {
			return permtree.Allow // the tool's own check with its target decides
		}
		return permtree.Off
	}
	if tn.target != "" && a.Kind == tn.kind && a.Target != "" {
		return t.Decide(h, tn.id, []string{a.Target}, now)
	}
	if tn.host != "" && a.Kind == netgate.Kind && a.Target == tn.host {
		// An MCP tool's call going out to its own server: the tool's name decided it, and this only
		// confirms the holder has the tool. Any other host (a redirect) is no reach the tool has.
		if t.Offers(h, tn.id, now) {
			return permtree.Allow
		}
		return permtree.Off
	}
	p.log.ErrorContext(ctx, "permission denied: the tool checked a Kind its node is not decided by",
		"tool", a.Tool, "kind", a.Kind, "node", tn.id)
	return permtree.Off
}

// ask is the ruling for an Ask: how long an answer may be remembered, and the widenings on offer.
// Only a chat's answer is remembered, and never on a locked place or where the extension's column is
// what asks; everyone else is asked every time.
func (p *Permissions) ask(t *permtree.Tree, h permtree.Holder, tn toolNode, a gate.Action, extAllows bool, now time.Time) gate.Ruling {
	none := []gate.Grant{}
	q := question(h, tn, a)
	if !extAllows {
		return gate.AskWith(gate.RecallNever, none...)
	}
	if _, _, err := t.RuleFor(q, permtree.Answer{Choice: permtree.Always}, now, p.while()); err != nil {
		return gate.AskWith(gate.RecallNever, none...)
	}
	suggest := none
	if tn.target != "" {
		for _, wide := range tn.target.Widen(a.Target) {
			if _, _, err := t.RuleFor(q, permtree.Answer{Choice: permtree.Always, Widen: wide}, now, p.while()); err == nil {
				suggest = append(suggest, gate.Grant{Kind: a.Kind, Target: wide})
			}
		}
	}
	return gate.AskWith(gate.RecallAlways, suggest...)
}

// question is the ask a check puts to the tree.
func question(h permtree.Holder, tn toolNode, a gate.Action) permtree.Question {
	q := permtree.Question{Holder: h, Node: tn.id}
	if tn.target != "" {
		q.Target = a.Target
	}
	return q
}

// Allowed is the gate's grant lookup. The tree's Decide has already read every stored rule, so an
// Ask means no rule covers the call; there is nothing more to look up.
func (p *Permissions) Allowed(context.Context, gate.Action) bool { return false }

// Remember stores a human's answer as the rule RuleFor makes of it: for a while, a timed Allow in
// the asking chat's own column; always, an Allow in the chat column on the target or the widening
// chosen. Anything RuleFor refuses (another holder, a locked place) is not stored, and says why.
func (p *Permissions) Remember(ctx context.Context, a gate.Action, g gate.Grant, recall gate.Recall) error {
	var choice permtree.Choice
	switch recall {
	case gate.RecallSession:
		choice = permtree.ForAWhile
	case gate.RecallAlways:
		choice = permtree.Always
	default:
		return nil
	}
	if a.Kind == secret.UseKind {
		return p.rememberSecret(ctx, a, choice)
	}
	h, ok := permtree.HolderOf(ctx)
	if !ok {
		return errors.New("an answer without a holder")
	}
	st := p.cur.Load()
	if st.tree == nil {
		return fmt.Errorf("%s cannot be read: %w", permissionsFile, st.broken)
	}
	tn, ok := st.tools[a.Tool]
	if !ok {
		return fmt.Errorf("tool %q is no node", a.Tool)
	}
	ans := permtree.Answer{Choice: choice}
	if tn.target != "" && g.Target != a.Target {
		ans.Widen = g.Target
	}
	now := time.Now()
	r, ok, err := st.tree.RuleFor(question(h, tn, a), ans, now, p.while())
	if err != nil || !ok {
		return err
	}
	return p.set(r)
}

var (
	_ gate.Policy = (*Permissions)(nil)
	_ gate.Grants = (*Permissions)(nil)
)

// cage is the part of a snapshot's toolset holder h is offered: every tool whose node is not Off for
// h, and code_run only when it is, dispatching over exactly the base tools offered. What is not
// offered does not exist for the holder; what is offered is still decided per call.
func (p *Permissions) cage(s *snapshot, h permtree.Holder) (agentkit.ToolSet, error) {
	st := p.cur.Load()
	if st.tree == nil {
		return agentkit.ToolSet{}, nil
	}
	now := time.Now()
	offers := func(name string) bool {
		tn, ok := st.tools[name]
		return ok && st.tree.Offers(h, tn.id, now)
	}
	set, err := tools.Compose(s.base.Select(offers), offers(tools.CodeRunTool))
	if err != nil {
		return nil, err
	}
	for name, t := range s.extra {
		if offers(name) {
			set[name] = t
		}
	}
	return set, nil
}
