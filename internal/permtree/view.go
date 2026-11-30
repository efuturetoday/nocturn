package permtree

import (
	"maps"
	"path"
	"slices"
	"strings"
	"time"
)

// View is the tree as a UI renders it: one row per group, tool, secret and target pattern, one column
// per holder asked for, each cell with where it came from.
type View struct {
	Holders []Holder  `json:"holders"`
	Groups  []ViewRow `json:"groups"`
	// Unplaced are the stored rules that decide nothing (see Tree.Unplaced), shown so that nothing
	// stored is out of sight.
	Unplaced []Rule `json:"unplaced,omitempty"`
}

// ViewRow is a node of the tree, or a target pattern under a tool.
type ViewRow struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Kind is "group", "tool", "secret" or "target".
	Kind string `json:"kind"`
	// Pattern is a target row's pattern; Type a tool's target type.
	Pattern      string     `json:"pattern,omitempty"`
	Type         TargetType `json:"type,omitempty"`
	From         string     `json:"from,omitempty"`
	Destinations []string   `json:"destinations,omitempty"`
	// Locked: answers cannot set Allow here.
	Locked bool `json:"locked,omitempty"`
	// Cells are in the order of View.Holders.
	Cells    []ViewCell `json:"cells"`
	Children []ViewRow  `json:"children,omitempty"`
}

// ViewCell is one holder's effective cell at a row. In the Chat column, Ticks lists the timed Allows
// single chats hold at that very place.
type ViewCell struct {
	Holder Holder `json:"holder"`
	Effect
	Ticks []Tick `json:"ticks,omitempty"`
	// Beyond says the holder cannot reach the place at all: its kind is caged (an extension's own
	// code, a widget, a watch) and its own column names nothing here or below. The cell is Off and
	// setting it would decide nothing.
	Beyond bool `json:"beyond,omitempty"`
}

// Tick is one chat's timed Allow.
type Tick struct {
	Chat  string    `json:"chat"`
	Until time.Time `json:"until"`
}

// View renders the tree for the holders, at now. A row's cell is what that place resolves to on its
// own; a tool with a target type shows its node's cell, which its unlisted targets inherit.
func (t *Tree) View(holders []Holder, now time.Time) View {
	v := View{Holders: slices.Clone(holders), Unplaced: t.Unplaced()}
	reach := t.reaches(holders, now)
	children := map[string][]string{}
	ids := slices.Collect(maps.Keys(t.nodes))
	ids = append(ids, slices.Collect(maps.Keys(t.groups))...)
	for _, id := range ids {
		children[parent(id)] = append(children[parent(id)], id)
	}
	var build func(id string) ViewRow
	build = func(id string) ViewRow {
		row := ViewRow{ID: id, Name: path.Base(id), Kind: "group"}
		p := place{node: id}
		if n, ok := t.nodes[id]; ok {
			row.Kind, row.Type, row.From, row.Destinations = "tool", n.Target, n.From, slices.Clone(n.Destinations)
			if n.Secret() {
				row.Kind = "secret"
			}
		}
		row.Locked = t.locked(t.defaultsOf([]Holder{Chat}), p)
		row.Cells = t.cells(holders, p, "", now, reach)
		for _, c := range slices.Sorted(slices.Values(children[id])) {
			row.Children = append(row.Children, build(c))
		}
		if row.Type != "" {
			for _, pat := range t.allPatterns(holders, id, now) {
				pp := place{node: id, target: equal(pat)}
				row.Children = append(row.Children, ViewRow{
					ID: id, Name: pat, Kind: "target", Pattern: pat,
					Locked: t.locked(t.defaultsOf([]Holder{Chat}), pp),
					Cells:  t.cells(holders, pp, pat, now, reach),
				})
			}
		}
		return row
	}
	for _, g := range slices.Sorted(slices.Values(children[""])) {
		v.Groups = append(v.Groups, build(g))
	}
	return v
}

func (t *Tree) cells(holders []Holder, p place, pattern string, now time.Time, reach map[Holder]map[string]bool) []ViewCell {
	out := make([]ViewCell, 0, len(holders))
	for _, h := range holders {
		c := ViewCell{Holder: h, Effect: t.resolve(h, p, now)}
		if r, caged := reach[h]; caged {
			c.Beyond = !r[p.node]
		}
		if h == Chat {
			for _, r := range t.stored[p.node] {
				id, tick := r.Holder.chatID()
				if tick && r.Target == pattern && !r.Expired(now) {
					c.Ticks = append(c.Ticks, Tick{Chat: id, Until: r.Until})
				}
			}
			slices.SortFunc(c.Ticks, func(a, b Tick) int { return strings.Compare(a.Chat, b.Chat) })
		}
		out = append(out, c)
	}
	return out
}

// reaches is, for each caged holder among holders, the places it can reach: every node its own
// column names in the default or the stored layer, and the groups above them. A holder that is not
// caged has no entry: it reaches everywhere.
func (t *Tree) reaches(holders []Holder, now time.Time) map[Holder]map[string]bool {
	out := map[Holder]map[string]bool{}
	for _, h := range holders {
		if !h.caged() {
			continue
		}
		at := map[string]bool{}
		mark := func(node string) {
			for n := node; n != ""; n = parent(n) {
				at[n] = true
			}
		}
		for node := range t.defaultsOf([]Holder{h}) {
			mark(node)
		}
		for node, rules := range t.stored {
			for _, r := range rules {
				if r.Holder == h && !r.Expired(now) {
					mark(node)
				}
			}
		}
		out[h] = at
	}
	return out
}

// allPatterns lists the target patterns on a node over the holders' columns and every chat's ticks.
func (t *Tree) allPatterns(holders []Holder, node string, now time.Time) []string {
	seen := map[string]bool{}
	for _, h := range holders {
		for _, p := range t.patterns(h.chain(), node, now) {
			seen[p] = true
		}
	}
	for _, r := range t.stored[node] {
		if _, tick := r.Holder.chatID(); tick && r.Target != "" && !r.Expired(now) {
			seen[r.Target] = true
		}
	}
	return slices.Sorted(maps.Keys(seen))
}
