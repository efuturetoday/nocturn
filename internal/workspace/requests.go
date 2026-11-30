package workspace

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/agent"
	"github.com/efuturetoday/nocturn/internal/kinds"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/tools"
)

// An agent's tools: is a request. What the agent may do is its column of the permission tree, which
// holds nothing until the owner accepts the request — as an app's permissions are accepted when it is
// installed. Until the app has a screen for it, the terminal accepts (`nocturn agent accept`), and the
// daemon says in its log and on the phone when an agent asks for more than it was given.

// AgentAccess is an agent's request beside what its column holds.
type AgentAccess struct {
	Agent string
	// Requested is the built-in tools its tools: asks for, sorted.
	Requested []string
	// Accepted is the cell stored for the agent at each tool it has one for, requested or not.
	Accepted map[string]permtree.Cell
	// Proposed is the cell accepting the request would give each requested tool: what its Kind gives
	// an unwatched run.
	Proposed map[string]permtree.Cell
	// Pending is what is requested and has no rule at all: Off until the owner accepts it.
	Pending []string
}

// Asks reports whether any accepted cell asks: such an agent's runs ask a person out of band, and an
// agent without one never asks anybody.
func (a AgentAccess) Asks() bool {
	for _, c := range a.Accepted {
		if c == permtree.Ask {
			return true
		}
	}
	return false
}

// agentAccess reads an agent's access from the stored rules.
func agentAccess(k *kinds.Registry, a agent.Agent, rules []permtree.Rule) AgentAccess {
	out := AgentAccess{Agent: a.Name, Requested: requestedTools(a), Accepted: map[string]permtree.Cell{}, Proposed: map[string]permtree.Cell{}}
	h := permtree.Agent(a.Name)
	for _, r := range rules {
		name, ok := strings.CutPrefix(r.Node, permtree.GroupBuiltin+"/")
		if !ok || r.Holder != h {
			continue
		}
		// One cell per tool: where the node and "*" both hold one, the stricter is what it gets.
		if c, seen := out.Accepted[name]; !seen || r.Cell < c {
			out.Accepted[name] = r.Cell
		}
	}
	for _, name := range out.Requested {
		out.Proposed[name] = acceptedRule(k, a.Name, name, permtree.SourceOwner).Cell
		if _, ok := out.Accepted[name]; !ok {
			out.Pending = append(out.Pending, name)
		}
	}
	return out
}

// acceptRules is what accepting an agent's request stores: per requested tool the Kind's unattended
// rule (acceptedRule), set by the owner. Accepting replaces what the agent had at those tools.
func acceptRules(k *kinds.Registry, a agent.Agent) []permtree.Rule {
	var out []permtree.Rule
	for _, name := range requestedTools(a) {
		out = append(out, acceptedRule(k, a.Name, name, permtree.SourceOwner))
	}
	return out
}

// acceptRulesAs is acceptRules with the owner's own cell for some of the requested tools.
func acceptRulesAs(k *kinds.Registry, a agent.Agent, cells map[string]permtree.Cell) ([]permtree.Rule, error) {
	requested := requestedTools(a)
	for _, name := range slices.Sorted(maps.Keys(cells)) {
		if !slices.Contains(requested, name) {
			return nil, fmt.Errorf("agent %q did not request %q", a.Name, name)
		}
		if c := cells[name]; c != permtree.Allow && c != permtree.Ask && c != permtree.Off {
			return nil, fmt.Errorf("%s: %s is not a cell to give a tool", name, c)
		}
	}
	out := acceptRules(k, a)
	for i, r := range out {
		name := strings.TrimPrefix(r.Node, permtree.GroupBuiltin+"/")
		c, ok := cells[name]
		if !ok {
			continue
		}
		// Allow on a tool with targets is the explicit "*", as accepting a Kind that ran free gives; an
		// Ask or an Off holds for every target from the node.
		r.Cell, r.Target = c, ""
		if spec, known := k.Spec(builtinTools[name]); known && spec.Target != "" && c == permtree.Allow {
			r.Target = "*"
		}
		out[i] = r
	}
	return out, nil
}

// withAccepted replaces the agent's rules at the requested tools with accepted ones.
func withAccepted(rules, accepted []permtree.Rule) []permtree.Rule {
	for _, r := range accepted {
		rules = slices.DeleteFunc(rules, func(o permtree.Rule) bool {
			return o.Holder == r.Holder && o.Node == r.Node && (o.Target == "" || o.Target == "*")
		})
	}
	return append(rules, accepted...)
}

// AgentAccess is the named agent's request beside what its column holds.
func (w *Workspace) AgentAccess(name string) (AgentAccess, error) {
	a, ok := w.snapshot().agents.Get(name)
	if !ok {
		return AgentAccess{}, fmt.Errorf("workspace %q: no agent %q", w.name, name)
	}
	w.perms.mu.Lock()
	rules := slices.Clone(w.perms.rules)
	w.perms.mu.Unlock()
	return agentAccess(w.kinds, a, rules), nil
}

// AcceptAgent accepts the named agent's request: what its tools: asks for becomes its column, with
// the cell its Kind gives an unwatched run, or the cell the owner names for a tool in cells (allow,
// ask or off: off refuses it for good, and it is no longer pending). A tool in cells that the agent
// did not request is refused, and nothing is stored. It returns the rules it stored.
func (w *Workspace) AcceptAgent(name string, cells map[string]permtree.Cell) ([]permtree.Rule, error) {
	a, ok := w.snapshot().agents.Get(name)
	if !ok {
		return nil, fmt.Errorf("workspace %q: no agent %q", w.name, name)
	}
	accepted, err := acceptRulesAs(w.kinds, a, cells)
	if err != nil {
		return nil, err
	}
	if err := w.perms.change(func(rs []permtree.Rule) []permtree.Rule { return withAccepted(rs, accepted) }); err != nil {
		return nil, err
	}
	w.log.With("component", "permissions").Info("accepted an agent's request", "agent", name, "rules", len(accepted))
	return accepted, nil
}

// AgentAccessIn reads an agent's access from a workspace folder without opening the workspace: what
// the terminal shows beside a daemon that holds the workspace open.
func AgentAccessIn(dir, name string) (AgentAccess, error) {
	a, rules, err := agentAndRules(dir, name)
	if err != nil {
		return AgentAccess{}, err
	}
	k, err := kinds.New(gateKindSpecs()...)
	if err != nil {
		return AgentAccess{}, err
	}
	return agentAccess(k, a, rules), nil
}

// AcceptAgentIn accepts an agent's request in a workspace folder without opening the workspace. A
// daemon holding it open reads the change at its next reload (`nocturn reload`). A workspace that has
// never been opened with the permission tree is refused: its first open carries what decided before
// into the tree, which a permissions.json written here first would stop.
func AcceptAgentIn(dir, name string) ([]permtree.Rule, error) {
	if _, err := os.Stat(filepath.Join(dir, permissionsFile)); errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%s has no %s yet; open the workspace once (nocturn, or nocturn serve) so what it "+
			"had before is carried over, then accept", dir, permissionsFile)
	}
	a, rules, err := agentAndRules(dir, name)
	if err != nil {
		return nil, err
	}
	k, err := kinds.New(gateKindSpecs()...)
	if err != nil {
		return nil, err
	}
	accepted := acceptRules(k, a)
	if err := writeRules(filepath.Join(dir, permissionsFile), withAccepted(rules, accepted)); err != nil {
		return nil, err
	}
	return accepted, nil
}

func agentAndRules(dir, name string) (agent.Agent, []permtree.Rule, error) {
	var diag agentkit.Diagnostics
	a, ok := agent.Discover(filepath.Join(dir, "agents"), &diag).Get(name)
	if !ok {
		return agent.Agent{}, nil, fmt.Errorf("no agent %q in %s", name, dir)
	}
	rules, err := readRules(filepath.Join(dir, permissionsFile))
	if err != nil {
		return agent.Agent{}, nil, fmt.Errorf("%s: %w", permissionsFile, err)
	}
	return a, rules, nil
}

// notePending says, in the log and on the phone, when an agent asks for tools of this workspace it
// was not given; once per change of what it asks for, not on every reload.
func (w *Workspace) notePending() {
	log := w.log.With("component", "permissions")
	have := w.snapshot().layer.tools
	for _, a := range w.snapshot().agents.All() {
		acc, err := w.AgentAccess(a.Name)
		if err != nil {
			continue
		}
		pending := slices.DeleteFunc(slices.Clone(acc.Pending), func(name string) bool {
			_, ok := have[name]
			return !ok // a tool this workspace does not have (no mailbox, no embedder) is nothing to give
		})
		key := strings.Join(pending, ",")
		w.pendingMu.Lock()
		same := w.pending[a.Name] == key
		w.pending[a.Name] = key
		w.pendingMu.Unlock()
		if len(pending) == 0 || same {
			continue
		}
		log.Warn("an agent asks for tools it was not given; they are off until accepted",
			"agent", a.Name, "tools", pending, "action", "nocturn agent accept "+a.Name)
		msg := fmt.Sprintf("%s asks for %s. Until you accept (nocturn agent accept %s), it does not have them.",
			a.Name, strings.Join(pending, ", "), a.Name)
		if err := w.notify.Notify(context.Background(), tools.Notification{Kind: tools.NotifyKind, Title: "An agent asks for more", Message: msg}); err != nil {
			log.Warn("could not tell anyone about an agent's request", "agent", a.Name, "err", err)
		}
	}
}
