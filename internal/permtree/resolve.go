package permtree

import "time"

// Origin says where an effective cell came from.
type Origin string

const (
	// OriginSet: a stored rule at this very place.
	OriginSet Origin = "set"
	// OriginTimed: a chat's timed Allow at this very place.
	OriginTimed Origin = "timed"
	// OriginInherited: a stored Off or Ask above, or an Allow above counted as Ask.
	OriginInherited Origin = "inherited"
	// OriginDefault: the default layer, here or above.
	OriginDefault Origin = "default"
	// OriginNone: nothing anywhere says anything, which is Off.
	OriginNone Origin = "none"
)

// Effect is an effective cell and the rule it came from.
type Effect struct {
	Cell   Cell   `json:"cell"`
	Origin Origin `json:"origin"`
	// Node and Target are where the deciding rule sits, when it is not this place.
	Node   string    `json:"node,omitempty"`
	Target string    `json:"target,omitempty"`
	Until  time.Time `json:"until,omitzero"`
	Source Source    `json:"source,omitempty"`
}

// place is what is resolved: a node, and with target set, the level of its target patterns that
// target accepts. Without target the node itself is the place.
type place struct {
	node   string
	target func(pattern string) bool
}

// found is one layer's answer: the nearest set cell on the walk up, and whether it sits at the place
// itself.
type found struct {
	rule  Rule
	exact bool
	ok    bool
}

// resolve combines the stored layer and the default layer at a place:
//
//   - a stored rule at the place itself decides;
//   - a stored Off above decides, and so does a stored Ask above unless the default is Off;
//   - otherwise the default layer decides, by the same walk;
//   - otherwise a stored Allow above gives Ask (allow is not inherited), and nothing at all is Off.
//
// Allow found above the place, in either layer, counts as Ask.
func (t *Tree) resolve(h Holder, p place, now time.Time) Effect {
	chain := h.chain()
	defs := t.defaultsOf(chain)
	locked := t.locked(defs, p)
	s := walk(func(node string) []Rule { return t.stored[node] }, chain, p, locked, now)
	d := walk(func(node string) []Rule { return defs[node] }, chain, p, locked, now)

	switch {
	case s.ok && (s.exact || s.rule.Cell == Off):
		return effect(s, false)
	case s.ok && s.rule.Cell == Ask:
		if d.ok && capped(d) == Off {
			return effect(d, true)
		}
		return effect(s, false)
	case d.ok:
		return effect(d, true)
	case s.ok:
		return effect(s, false)
	default:
		return Effect{Cell: Off, Origin: OriginNone}
	}
}

func capped(f found) Cell {
	if !f.exact && f.rule.Cell == Allow {
		return Ask
	}
	return f.rule.Cell
}

func effect(f found, def bool) Effect {
	e := Effect{Cell: capped(f), Until: f.rule.Until, Source: f.rule.Source}
	switch {
	case def:
		e.Origin = OriginDefault
	case !f.exact:
		e.Origin = OriginInherited
	case !f.rule.Until.IsZero():
		e.Origin = OriginTimed
	default:
		e.Origin = OriginSet
	}
	if def || !f.exact {
		e.Node, e.Target = f.rule.Node, f.rule.Target
	}
	return e
}

// walk goes from the place up to its source and returns the first set cell of the holder chain.
func walk(rules func(node string) []Rule, chain []Holder, p place, locked bool, now time.Time) found {
	if p.target != nil {
		if r, ok := cellAt(rules(p.node), chain, locked, now, func(r Rule) bool { return r.Target != "" && p.target(r.Target) }); ok {
			return found{rule: r, exact: true, ok: true}
		}
	}
	for node := p.node; node != ""; node = parent(node) {
		if r, ok := cellAt(rules(node), chain, locked, now, func(r Rule) bool { return r.Target == "" }); ok {
			return found{rule: r, exact: p.target == nil && node == p.node, ok: true}
		}
	}
	return found{}
}

// cellAt is the deciding rule at one level. Per holder the most restrictive of its matching rules
// counts; across the chain an Off from any holder wins, and otherwise the nearest holder's (a chat's
// own timed Allow over Chat's Ask). Expired rules count for nothing, and under a lock neither do the
// Allows answers set.
func cellAt(rules []Rule, chain []Holder, locked bool, now time.Time, at func(Rule) bool) (Rule, bool) {
	var best []Rule
	for _, h := range chain {
		var pick Rule
		for _, r := range rules {
			if r.Holder != h || !at(r) || r.Expired(now) || (locked && r.Cell == Allow && r.Source.answer()) {
				continue
			}
			if pick.Cell == Unset || r.Cell < pick.Cell {
				pick = r
			}
		}
		if pick.Cell != Unset {
			best = append(best, pick)
		}
	}
	for _, r := range best {
		if r.Cell == Off {
			return r, true
		}
	}
	if len(best) > 0 {
		return best[0], true
	}
	return Rule{}, false
}

// locked reports whether a lock covers the place: on the node or above it, or on a target pattern of
// the node that accepts the target. A stored lock counts whoever's rule it is; a default lock counts
// for the holders defs was made for.
func (t *Tree) locked(defs map[string][]Rule, p place) bool {
	covers := func(r Rule, node string) bool {
		if !r.Locked {
			return false
		}
		if r.Target == "" {
			return true
		}
		return node == p.node && p.target != nil && p.target(r.Target)
	}
	for node := p.node; node != ""; node = parent(node) {
		for _, r := range t.stored[node] {
			if covers(r, node) {
				return true
			}
		}
		for _, r := range defs[node] {
			if covers(r, node) {
				return true
			}
		}
	}
	return false
}

// defaultsOf is the default layer of a holder chain by node. A chat's own column has none; it sees
// Chat's.
func (t *Tree) defaultsOf(chain []Holder) map[string][]Rule {
	if t.defaults == nil {
		return nil
	}
	out := map[string][]Rule{}
	for _, h := range chain {
		if _, tick := h.chatID(); tick {
			continue
		}
		for _, r := range t.defaults.Defaults(h) {
			if r.Holder == h && r.Source == SourceDefault {
				out[r.Node] = append(out[r.Node], r)
			}
		}
	}
	return out
}
