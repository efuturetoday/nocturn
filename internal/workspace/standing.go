package workspace

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/plugin"
	"github.com/efuturetoday/nocturn/internal/tools"
	"github.com/efuturetoday/nocturn/internal/widget"
)

// This file wires the widget engine (ADR-38) into the workspace: its calls go through the toolset
// and the permission tree as the holders widget:<name> and watch:<name>, and accepting a widget's or
// a watch's request is what writes its column — the same mechanism an agent's tools: request uses,
// no check of its own.

// standingCaller is the engine's Caller: a call through the holder's cage under the tree, as a remote
// device's call runs (CallRemote). A refresh has no approver, so an Ask there is a refusal rather
// than a question nobody is there to answer; an action key's call has the workspace's approver, so
// the person who pressed it is asked.
type standingCaller struct{ w *Workspace }

var _ widget.Caller = (*standingCaller)(nil)

func (c *standingCaller) Call(ctx context.Context, h permtree.Holder, tool, args string, attended bool) (string, error) {
	w := c.w
	cage, err := w.cage(h)
	if err != nil {
		return "", err
	}
	if _, ok := cage[tool]; !ok {
		return "", fmt.Errorf("%w: %s is not offered to %s; accept its request, or set it in the tree", gate.ErrDenied, tool, h)
	}
	var approver gate.Approver
	if attended {
		approver = w.approver
	}
	ctx = permtree.WithHolder(ctx, h)
	ctx = gate.With(ctx, w.perms, w.perms, approver)
	ctx = gate.WithLogger(ctx, agentkit.SlogLogger(w.log.With("component", "widget", "holder", string(h))))
	ctx = agentkit.WithResultFilter(ctx, w.sec.scanner.RedactResult)
	return cage.Call(ctx, tool, args)
}

// StandingTool is one tool of a widget's or a watch's request, as the owner reviews it.
type StandingTool struct {
	Tool string
	Node string
	// Via is the plugin tool whose code calls Tool when the widget calls that plugin tool; "" for a
	// call the widget makes itself.
	Via string
	// Targets are what the refresh calls reach (each gets Allow); empty for a tool decided whole.
	Targets []string
	// Attended: an action key calls it, so accepting gives it Ask on the node — the person pressing
	// the key is asked.
	Attended bool
	// Proposed is the cell accepting gives it; Held what the column holds now at its node.
	Proposed permtree.Cell
	Held     permtree.Cell
}

// StandingAccess is a widget's or a watch's request beside what its column holds.
type StandingAccess struct {
	Name     string
	Kind     widget.Kind
	Holder   permtree.Holder
	Hash     string
	Tools    []StandingTool
	Accepted bool
	// Definition is the column of the template's accepted definition the widget runs under, when one
	// covers it (definitions.go); its own request then needs no acceptance, and Held is that column's.
	Definition permtree.Holder
	// Problem says why the request cannot be accepted as it is, if it cannot.
	Problem string
}

// Widgets is the workspace's widget engine.
func (w *Workspace) Widgets() *widget.Engine { return w.widgets }

// StandingAccess is the named widget's or watch's request, tool by tool, as accepting would write it.
func (w *Workspace) StandingAccess(name string) (StandingAccess, error) {
	rec, ok := w.widgets.Get(name)
	if !ok {
		return StandingAccess{}, fmt.Errorf("%w: %q", widget.ErrNotFound, name)
	}
	req, err := w.widgets.Request(name)
	if err != nil {
		return StandingAccess{}, err
	}
	acc := StandingAccess{Name: name, Kind: rec.Kind(), Holder: req.Holder, Hash: req.Hash,
		Accepted: rec.State.Status != widget.StatusPending, Definition: w.widgets.Covering(name)}
	tools, _, err := w.standingRules(req, nil)
	if err != nil {
		acc.Problem = err.Error()
	}
	held := req.Holder
	if acc.Definition != "" {
		held = acc.Definition
	}
	st := w.perms.cur.Load()
	for _, t := range tools {
		if st.tree != nil {
			t.Held = st.tree.Decide(held, t.Node, nil, time.Now())
		}
		acc.Tools = append(acc.Tools, t)
	}
	return acc, nil
}

// AcceptStanding accepts the named widget's or watch's request as shown (hash): its column becomes
// exactly what the request calls — Allow on each target a refresh reaches (on the node for a tool
// decided whole), Ask on the node of a tool an action key calls — or the owner's own cell for a tool
// named in cells (allow, ask or off). Whatever the column held before is replaced. It returns the
// rules it stored.
func (w *Workspace) AcceptStanding(name, hash string, cells map[string]permtree.Cell) ([]permtree.Rule, error) {
	req, err := w.widgets.Request(name)
	if err != nil {
		return nil, err
	}
	if req.Hash != hash {
		return nil, errors.New("the request changed since it was shown; look at it again")
	}
	_, rules, err := w.standingRules(req, cells)
	if err != nil {
		return nil, err
	}
	err = w.perms.apply(func(rs []permtree.Rule) ([]permtree.Rule, error) {
		rs = slices.DeleteFunc(rs, func(r permtree.Rule) bool { return r.Holder == req.Holder })
		return append(rs, rules...), nil
	}, true)
	if err != nil {
		return nil, err
	}
	if err := w.widgets.Accept(name, hash); err != nil {
		return nil, err
	}
	w.log.With("component", "permissions").Info("accepted a standing request", "holder", req.Holder, "rules", len(rules))
	return rules, nil
}

// standingRules is what a request asks for, tool by tool, and the rules accepting it writes. A call
// to a plugin's tool whose code reaches hosts it declares also asks for that reach: a row per base
// tool with a host target the plugin uses, the hosts as its targets and the plugin's tool as Via, so
// the widget's column holds what the plugin's code does for it and the owner sees every host.
func (w *Workspace) standingRules(req widget.Request, cells map[string]permtree.Cell) ([]StandingTool, []permtree.Rule, error) {
	snap := w.snapshot()
	nodes := snap.layer.tools
	reach := pluginReach(snap.plugins, nodes)
	rows := map[standingKey]*standingRow{}
	row := func(k standingKey, node string) *standingRow {
		r, ok := rows[k]
		if !ok {
			r = &standingRow{StandingTool: StandingTool{Tool: k.tool, Via: k.via, Node: node}}
			rows[k] = r
		}
		return r
	}
	var errs []error
	for _, c := range req.Calls {
		tn, ok := nodes[c.Tool]
		if !ok {
			errs = append(errs, fmt.Errorf("this workspace has no tool %q", c.Tool))
			continue
		}
		for _, r := range reach[c.Tool] {
			rr := row(standingKey{tool: r.Tool, via: c.Tool}, r.Node)
			rr.Targets = r.Targets
			if c.Attended {
				rr.Attended = true
			} else {
				rr.refreshes = true
			}
		}
		t := row(standingKey{tool: c.Tool}, tn.id)
		if c.Attended {
			t.Attended = true
			continue
		}
		if tn.target == "" {
			t.whole, t.refreshes = true, true
			continue
		}
		// Read the way the tool reads them: a plugin's or an MCP tool's mapping, a built-in tool's own
		// declaration (gate.Targeted). A tool with neither cannot be in a request.
		if !tn.mapping.Mapped() {
			errs = append(errs, fmt.Errorf("%s has no target mapping to read the targets of its call from; set its cells in the tree", c.Tool))
			continue
		}
		targets, _, err := tn.mapping.Extract([]byte(c.Args), nil)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", c.Tool, err))
			continue
		}
		for _, target := range targets {
			if !slices.Contains(t.Targets, target) {
				t.Targets = append(t.Targets, target)
			}
		}
		t.refreshes = t.refreshes || len(t.Targets) > 0
	}
	for tool := range cells {
		if !slices.ContainsFunc(slices.Collect(maps.Keys(rows)), func(k standingKey) bool { return k.tool == tool }) {
			errs = append(errs, fmt.Errorf("%s is not in the request", tool))
		}
	}
	keys := slices.SortedFunc(maps.Keys(rows), func(a, b standingKey) int {
		return cmp.Or(strings.Compare(a.tool, b.tool), strings.Compare(a.via, b.via))
	})
	var out []StandingTool
	var rules []permtree.Rule
	for _, k := range keys {
		t := rows[k]
		slices.Sort(t.Targets)
		t.Proposed = permtree.Ask
		if t.refreshes {
			t.Proposed = permtree.Allow
		}
		rule := func(target string, c permtree.Cell) {
			r := permtree.Rule{Node: t.Node, Target: target, Holder: req.Holder, Cell: c, Source: permtree.SourceOwner}
			if !slices.Contains(rules, r) {
				rules = append(rules, r) // a tool called directly and through a plugin is one node
			}
		}
		c, own := cells[k.tool]
		switch {
		case own && (c == permtree.Off || c == permtree.Ask):
			t.Proposed = c
			rule("", c)
		case own && c != permtree.Allow:
			errs = append(errs, fmt.Errorf("%s: %s is not a cell to give a tool", k.tool, c))
		case own && !t.refreshes:
			// The owner allows a tool only an action key calls: every call of it, written out (for a
			// plugin's reach, every host it declares).
			t.Proposed = permtree.Allow
			switch {
			case k.via != "":
				for _, target := range t.Targets {
					rule(target, permtree.Allow)
				}
			case nodes[k.tool].target != "":
				rule("*", permtree.Allow)
			default:
				rule("", permtree.Allow)
			}
		case !t.refreshes:
			rule("", permtree.Ask)
		case t.whole:
			rule("", permtree.Allow) // a tool decided whole: Allow covers the action keys too
		default:
			for _, target := range t.Targets {
				rule(target, permtree.Allow)
			}
			if t.Attended {
				rule("", permtree.Ask) // the action keys reach whatever else, asking
			}
		}
		out = append(out, t.StandingTool)
	}
	return out, rules, errors.Join(errs...)
}

// standingKey is one row of a request: a tool, and the plugin tool whose code calls it ("" for a
// call the widget makes itself).
type standingKey struct{ tool, via string }

// standingRow is a row as standingRules builds it.
type standingRow struct {
	StandingTool
	refreshes bool // a refresh calls it
	whole     bool // decided whole: no target type
}

// pluginReach is, per exposed plugin tool, what the plugin's code reaches on the network: for a plugin
// that declares hosts, a row per base tool with a host target it uses, the hosts its targets. A plugin
// without hosts has no reach a request can name.
func pluginReach(plugins []*plugin.Plugin, nodes map[string]toolNode) map[string][]StandingTool {
	out := map[string][]StandingTool{}
	for _, pl := range plugins {
		m := pl.Manifest()
		hosts := m.DeclaredHosts()
		if len(hosts) == 0 {
			continue
		}
		var reach []StandingTool
		for _, used := range pl.Uses() {
			if tn, ok := nodes[used]; ok && tn.target == permtree.Host {
				reach = append(reach, StandingTool{Tool: used, Node: tn.id, Targets: hosts})
			}
		}
		for _, td := range m.Tools {
			out[pl.Name()+"_"+td.Name] = reach
		}
	}
	return out
}

// standingReach is the engine's Reach: for each plugin tool the calls name, the rows of what its
// code reaches (pluginReach, the via rows of the request), one line each, sorted. The request's hash
// covers it, so a plugin that now declares other hosts, or uses other tools, waits for the owner.
func (w *Workspace) standingReach(calls []widget.Call) []byte {
	snap := w.snapshot()
	if snap == nil {
		return nil
	}
	reach := pluginReach(snap.plugins, snap.layer.tools)
	var lines []string
	for _, c := range calls {
		for _, r := range reach[c.Tool] {
			lines = append(lines, c.Tool+"\x00"+r.Tool+"\x00"+r.Node+"\x00"+strings.Join(r.Targets, ","))
		}
	}
	slices.Sort(lines)
	return []byte(strings.Join(slices.Compact(lines), "\n"))
}

// widgetTemplates finds a widget template among the current plugins.
func (w *Workspace) widgetTemplates(plugin, id string) (widget.Template, bool) {
	for _, p := range w.snapshot().plugins {
		if p.Name() != plugin {
			continue
		}
		for _, t := range p.Manifest().Widgets {
			if t.ID == id {
				return t, true
			}
		}
	}
	return widget.Template{}, false
}

// WidgetTemplate is one template a plugin offers, as a surface lists it, with its definition and
// whether the owner accepted it as it is (Access.Definition is zero when it has none).
type WidgetTemplate struct {
	Plugin   string
	Template widget.Template
	Access   DefinitionAccess
}

// WidgetTemplates lists every template the current plugins offer, by plugin and id.
func (w *Workspace) WidgetTemplates() []WidgetTemplate {
	var out []WidgetTemplate
	for _, p := range w.snapshot().plugins {
		for _, t := range p.Manifest().Widgets {
			acc, _ := w.definitionAccess(p.Name(), t.ID)
			out = append(out, WidgetTemplate{Plugin: p.Name(), Template: t, Access: acc})
		}
	}
	slices.SortFunc(out, func(a, b WidgetTemplate) int {
		return cmp.Or(strings.Compare(a.Plugin, b.Plugin), strings.Compare(a.Template.ID, b.Template.ID))
	})
	return out
}

// OnStandingChange wires a callback told every change of a widget or a watch (a run, a status, an
// acceptance, a removal), for pushing it to connected devices. It must not block. Set at wiring time.
func (w *Workspace) OnStandingChange(fn func(widget.Event)) { w.standingChanged.set(fn) }

// standingObserver is the one callback the daemon hangs on widget changes.
type standingObserver struct {
	mu sync.RWMutex
	fn func(widget.Event)
}

func (o *standingObserver) set(fn func(widget.Event)) {
	o.mu.Lock()
	o.fn = fn
	o.mu.Unlock()
}

func (o *standingObserver) tell(ev widget.Event) {
	o.mu.RLock()
	fn := o.fn
	o.mu.RUnlock()
	if fn != nil {
		fn(ev)
	}
}

// onStanding is the engine's OnChange: a widget or a watch whose request changed or which is gone
// loses its column, so nothing accepted for one description outlives it; then the daemon is told.
func (w *Workspace) onStanding(ev widget.Event) {
	if ev.Removed || ev.Reset {
		h := permtree.Widget(ev.Name)
		if ev.Kind == widget.KindWatch {
			h = permtree.Watch(ev.Name)
		}
		if err := w.perms.change(func(rs []permtree.Rule) []permtree.Rule {
			return slices.DeleteFunc(rs, func(r permtree.Rule) bool { return r.Holder == h })
		}); err != nil {
			w.log.Error("a widget's or watch's rules could not be dropped", "holder", h, "err", err)
		}
	}
	w.standingChanged.tell(ev)
}

// watchNotifier is how a watch's notify action reaches the household: the workspace's notifier, its
// text through the egress scanner first.
func (w *Workspace) watchNotifier(ctx context.Context, title, message string) error {
	if err := w.sec.scanner.ScanEgress(title, message); err != nil {
		return errors.New("the notice carries a stored secret and was not sent")
	}
	return w.notify.Notify(ctx, tools.Notification{Kind: tools.NotifyKind, Title: title, Message: message})
}
