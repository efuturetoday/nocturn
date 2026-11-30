package permtree

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"
)

// Tree is one workspace's permission tree: its nodes, the stored rules and the default layer under
// them. It is immutable; a change is a new Tree from the new rules. Safe for concurrent use as long
// as its Defaults is.
type Tree struct {
	nodes    map[string]Node
	groups   map[string]bool
	stored   map[string][]Rule
	unplaced []Rule
	defaults Defaults
}

// New builds a tree. It refuses a malformed or duplicate node, a node that is also the group of
// another, invalid stored rules (see Validate), and a default layer whose rules are not defaults of
// the holder they were asked for. defaults may be nil: no default layer.
//
// Rules on nodes the tree does not have, or with a target pattern where the node has no target type,
// are kept but decide nothing; Unplaced lists them.
func New(nodes []Node, rules []Rule, defaults Defaults) (*Tree, error) {
	t := &Tree{
		nodes:    make(map[string]Node, len(nodes)),
		groups:   make(map[string]bool),
		stored:   make(map[string][]Rule),
		defaults: defaults,
	}
	var errs []error
	for _, n := range nodes {
		if err := n.Validate(); err != nil {
			errs = append(errs, err)
			continue
		}
		if _, dup := t.nodes[n.ID]; dup {
			errs = append(errs, errorf("node %s given twice", n.ID))
		}
		n.Destinations = slices.Clone(n.Destinations)
		t.nodes[n.ID] = n
		for g := parent(n.ID); g != ""; g = parent(g) {
			t.groups[g] = true
		}
	}
	for id := range t.nodes {
		if t.groups[id] {
			errs = append(errs, errorf("node %s is also a group", id))
		}
	}
	if err := Validate(rules); err != nil {
		errs = append(errs, err)
	}
	if err := validDefaults(defaults); err != nil {
		errs = append(errs, err)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	for _, r := range rules {
		if t.placed(r) {
			t.stored[r.Node] = append(t.stored[r.Node], r)
		} else {
			t.unplaced = append(t.unplaced, r)
		}
	}
	sortRules(t.unplaced)
	return t, nil
}

// validDefaults asks the layer for one holder of each kind and checks what comes back.
func validDefaults(d Defaults) error {
	if d == nil {
		return nil
	}
	var errs []error
	for _, h := range [...]Holder{Chat, Voice, Agent("probe"), Remote("probe")} {
		for _, r := range d.Defaults(h) {
			switch {
			case r.Source != SourceDefault || r.Holder != h:
				errs = append(errs, errorf("%s: a default must be the asked holder's, with source default", r.place()))
			default:
				errs = append(errs, r.Validate())
			}
		}
	}
	return errors.Join(errs...)
}

// placed reports whether a rule sits where the tree can apply it.
func (t *Tree) placed(r Rule) bool {
	if r.Target == "" {
		_, leaf := t.nodes[r.Node]
		return leaf || t.groups[r.Node]
	}
	n, ok := t.nodes[r.Node]
	return ok && n.Target != ""
}

// Node returns a leaf of the tree.
func (t *Tree) Node(id string) (Node, bool) {
	n, ok := t.nodes[id]
	return n, ok
}

// Unplaced lists the stored rules that decide nothing because the tree has no place for them: their
// node is gone, or they name a target pattern on a node without a target type. They are kept, and
// would decide again if the node came back.
func (t *Tree) Unplaced() []Rule { return slices.Clone(t.unplaced) }

// Decide is the cell of a call: holder h calling node with targets, at now. Every target must pass,
// so the answer is the most restrictive over them. A chat's own column sees Chat's rules as well.
//
// It is Off for an invalid holder, a node the tree does not have (groups included), a target that is
// empty, targets given to a tool without a target mapping, and a secret sent anywhere but its
// destinations (the targets, for a secret, are the hosts it would go to; none is Off). A mapped tool
// called without targets gets its node's own cell, with Allow counted as Ask: Allow holds only on
// what was set, and no target was.
func (t *Tree) Decide(h Holder, node string, targets []string, now time.Time) Cell {
	n, ok := t.nodes[node]
	if !ok || h.Validate() != nil {
		return Off
	}
	switch {
	case n.Secret():
		if !n.sends(targets) {
			return Off
		}
		return t.resolve(h, place{node: node}, now).Cell
	case n.Target == "":
		if len(targets) > 0 {
			return Off
		}
		return t.resolve(h, place{node: node}, now).Cell
	case len(targets) == 0:
		return min(t.resolve(h, place{node: node}, now).Cell, Ask)
	}
	c := Allow
	for _, target := range targets {
		if target == "" {
			return Off
		}
		c = stricter(c, t.resolve(h, place{node: node, target: func(p string) bool { return n.Target.Match(p, target) }}, now).Cell)
	}
	return c
}

// Offered lists the nodes holder h has at now, sorted by ID: every tool and secret that is not Off.
// That is what the model is shown, so a node missing here does not exist for the holder. A tool with
// a target type is offered when its node or any target pattern on it is not Off; a secret only when
// it has a destination.
func (t *Tree) Offered(h Holder, now time.Time) []Node {
	if h.Validate() != nil {
		return nil
	}
	var out []Node
	for _, id := range slices.Sorted(maps.Keys(t.nodes)) {
		if t.Offers(h, id, now) {
			out = append(out, t.nodes[id])
		}
	}
	return out
}

// Offers reports whether Offered lists node for h at now: the one node's question, for a caller that
// has a tool in hand and asks whether the holder has it at all.
func (t *Tree) Offers(h Holder, node string, now time.Time) bool {
	n, ok := t.nodes[node]
	if !ok || h.Validate() != nil || (n.Secret() && len(n.Destinations) == 0) {
		return false
	}
	return t.resolve(h, place{node: node}, now).Cell != Off || t.patternOffered(h, n, now)
}

func (t *Tree) patternOffered(h Holder, n Node, now time.Time) bool {
	if n.Target == "" {
		return false
	}
	for _, p := range t.patterns(h.chain(), n.ID, now) {
		if t.resolve(h, place{node: n.ID, target: equal(p)}, now).Cell != Off {
			return true
		}
	}
	return false
}

// patterns lists the target patterns rules of the holders give on a node, stored and default.
func (t *Tree) patterns(chain []Holder, node string, now time.Time) []string {
	seen := map[string]bool{}
	add := func(rs []Rule) {
		for _, r := range rs {
			if r.Node == node && r.Target != "" && !r.Expired(now) && slices.Contains(chain, r.Holder) {
				seen[r.Target] = true
			}
		}
	}
	add(t.stored[node])
	add(t.defaultsOf(chain)[node])
	return slices.Sorted(maps.Keys(seen))
}

func equal(pattern string) func(string) bool { return func(p string) bool { return p == pattern } }

// Locked reports whether a lock covers calling node with target for h: on the node or above it, or
// on a target pattern that accepts the target. target is "" for the node itself, and for a tool
// without a target mapping or a secret. Answers cannot set Allow where it is true.
func (t *Tree) Locked(h Holder, node, target string) bool {
	n, ok := t.nodes[node]
	if !ok {
		return false
	}
	p := place{node: node}
	if target != "" && n.Target != "" {
		p.target = func(pattern string) bool { return n.Target.Match(pattern, target) }
	}
	return t.locked(t.defaultsOf(h.chain()), p)
}

// Placement says what an owner's rule at node and target would sit on: a tool or secret of the tree
// (leaf), or a group of them. It refuses a node the tree does not have, a target pattern on a group,
// one on a tool or secret that has no target type, and one its type's matcher refuses. The Node is the leaf when there is one.
func (t *Tree) Placement(node, target string) (Node, bool, error) {
	if n, ok := t.nodes[node]; ok {
		if target != "" && n.Target == "" {
			return n, true, errorf("%s has no targets (it is decided by its name), so a target pattern %q has no place", node, target)
		}
		if target != "" {
			if err := n.Target.ValidatePattern(target); err != nil {
				return n, true, err
			}
		}
		return n, true, nil
	}
	if t.groups[node] {
		if target != "" {
			return Node{}, false, errorf("%s is a group; target patterns sit under a tool", node)
		}
		return Node{}, false, nil
	}
	return Node{}, false, errorf("no node %q in the tree", node)
}

// AllowWarning is what an owner should be told about an Allow set at node with no target pattern on a
// tool that takes targets: it covers none of them, and "*" is every one. "" when there is nothing to say.
func AllowWarning(n Node, target string, c Cell) string {
	if n.Target == "" || target != "" || c != Allow {
		return ""
	}
	return fmt.Sprintf("allow on %s covers no target (it takes %s patterns): allow on \"*\" for every one", n.ID, n.Target)
}
