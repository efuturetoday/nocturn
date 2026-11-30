package workspace

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/plugin"
	"github.com/efuturetoday/nocturn/internal/widget"
)

// A plugin's templates are accepted once (ADR-40): the definition of each (widget.Definition, from
// plugin.json alone) is what the owner accepts with the plugin, and its column
// widget:<plugin>/<template> holds the rules for every call it declares. Every widget made from the
// template that lies within it runs under that column with no question of its own; one that does not
// keeps its own column and request (standing.go), as every widget did before.

// definitionsOf is every current plugin's template definitions, by "<plugin>/<template>". A template
// that has none (it could not have loaded, Manifest.Validate computes them) is left out and logged.
func definitionsOf(plugins []*plugin.Plugin, warn func(msg string, args ...any)) map[string]widget.Definition {
	out := map[string]widget.Definition{}
	for _, p := range plugins {
		defs, err := p.Manifest().Definitions()
		if err != nil {
			warn("a plugin's widget templates have no definition; they are accepted per widget", "plugin", p.Name(), "err", err)
			continue
		}
		for _, d := range defs {
			out[d.Plugin+"/"+d.Template] = d
		}
	}
	return out
}

// definition is the definition of plugin's template id as the plugins are now: the engine's
// Definitions.
func (w *Workspace) definition(plugin, id string) (widget.Definition, bool) {
	snap := w.snapshot()
	if snap == nil {
		return widget.Definition{}, false
	}
	d, ok := snap.definitions[plugin+"/"+id]
	return d, ok
}

// toolReadOnly reports whether a tool of the toolset declares that it only reads: a built-in by its
// spec (gate.ReadOnly), a plugin's by readOnly in plugin.json, an MCP server's by readOnlyHint. It is
// the engine's ReadOnly: a widget's or a watch's source must.
func (w *Workspace) toolReadOnly(tool string) bool {
	snap := w.snapshot()
	if snap == nil {
		return false
	}
	tn, ok := snap.layer.tools[tool]
	return ok && tn.readOnly
}

// AcceptDefinition accepts the definition of plugin's template id as shown (hash): its column becomes
// exactly what the definition calls at the household's places now (as AcceptStanding writes a
// widget's: Allow on each target a refresh reaches, Ask on the node of a tool only an action key
// calls), replacing whatever it held, and every widget made from it within it runs. It returns the
// rules it stored.
func (w *Workspace) AcceptDefinition(plugin, id, hash string) ([]permtree.Rule, error) {
	d, ok := w.definition(plugin, id)
	if !ok {
		return nil, fmt.Errorf("no widget template %s/%s", plugin, id)
	}
	if d.Hash != hash {
		return nil, errors.New("the template's request changed since it was shown; look at it again")
	}
	rules, err := w.writeDefinition(d)
	if err != nil {
		return nil, err
	}
	if err := w.widgets.AcceptDefinition(d); err != nil {
		return nil, err
	}
	w.log.With("component", "permissions").Info("accepted a template's definition", "holder", d.Holder, "rules", len(rules))
	return rules, nil
}

// RevokeDefinition takes back the acceptance of plugin's template id: its column is emptied, and the
// widgets made from it run on their own acceptance again, or wait for one.
func (w *Workspace) RevokeDefinition(plugin, id string) error {
	return w.dropDefinition(widget.TemplateHolder(plugin, id))
}

// writeDefinition replaces d's column with the rules of its calls at the household's places now.
func (w *Workspace) writeDefinition(d widget.Definition) ([]permtree.Rule, error) {
	rules, err := w.definitionRules(d, w.household.Get().PlaceNames())
	if err != nil {
		return nil, err
	}
	err = w.perms.apply(func(rs []permtree.Rule) ([]permtree.Rule, error) {
		rs = slices.DeleteFunc(rs, func(r permtree.Rule) bool { return r.Holder == d.Holder })
		return append(rs, rules...), nil
	}, true)
	return rules, err
}

// dropDefinition forgets an accepted definition and empties its column.
func (w *Workspace) dropDefinition(h permtree.Holder) error {
	err := w.perms.change(func(rs []permtree.Rule) []permtree.Rule {
		return slices.DeleteFunc(rs, func(r permtree.Rule) bool { return r.Holder == h })
	})
	return errors.Join(err, w.widgets.DropDefinition(h))
}

// syncDefinitions holds every accepted definition to the plugins as they are now. One whose template
// is gone, or whose request changed (an update: another call, interval, place or reach), is no longer
// accepted, and its column goes with it: the owner is asked again, never later than the update, and
// nothing accepted for the old request outlives it.
func (w *Workspace) syncDefinitions() {
	if w.widgets == nil {
		return
	}
	snap := w.snapshot()
	if snap == nil {
		return
	}
	current := map[permtree.Holder]widget.Definition{}
	for _, d := range snap.definitions {
		current[d.Holder] = d
	}
	log := w.log.With("component", "permissions")
	accepted := w.widgets.Definitions()
	for _, h := range slices.Sorted(maps.Keys(accepted)) {
		if d, ok := current[h]; ok && d.Hash == accepted[h] {
			continue
		}
		log.Info("a template's request changed or is gone; its acceptance is dropped", "holder", h)
		if err := w.dropDefinition(h); err != nil {
			log.Error("a template's acceptance could not be dropped", "holder", h, "err", err)
		}
	}
}

// followPlaces moves every accepted definition's column from the household's places before to the
// ones now: "any of the household's places" is what was accepted, so a new place gets its rules and a
// removed one loses them. Only those: whatever else the owner changed in the column stays as it is.
func (w *Workspace) followPlaces(before, now []string) {
	if w.widgets == nil || w.snapshot() == nil {
		return
	}
	log := w.log.With("component", "permissions")
	accepted := w.widgets.Definitions()
	for _, d := range w.snapshot().definitions {
		if accepted[d.Holder] != d.Hash {
			continue
		}
		old, errOld := w.definitionRules(d, before)
		next, errNow := w.definitionRules(d, now)
		if err := errors.Join(errOld, errNow); err != nil {
			log.Error("a template's column could not follow the household's places", "holder", d.Holder, "err", err)
			continue
		}
		err := w.perms.apply(func(rs []permtree.Rule) ([]permtree.Rule, error) {
			rs = slices.DeleteFunc(rs, func(r permtree.Rule) bool { return slices.Contains(old, r) && !slices.Contains(next, r) })
			for _, r := range next {
				if !slices.Contains(old, r) && !slices.Contains(rs, r) {
					rs = append(rs, r)
				}
			}
			return rs, nil
		}, true)
		if err != nil {
			log.Error("a template's column could not follow the household's places", "holder", d.Holder, "err", err)
		}
	}
}

// definitionRules is the rules d's column holds at places.
func (w *Workspace) definitionRules(d widget.Definition, places []string) ([]permtree.Rule, error) {
	req, err := d.Request(widget.Env{Places: places})
	if err != nil {
		return nil, err
	}
	_, rules, err := w.standingRules(req, nil)
	return rules, err
}

// placesWatch tells syncDefinitions when the household's places changed, and only then: a profile
// change of its language leaves every column alone.
type placesWatch struct {
	mu   sync.Mutex
	last []string
}

// changed reports whether names differ from the places seen last, which it returns, and remembers
// them.
func (p *placesWatch) changed(names []string) ([]string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	names = slices.Sorted(slices.Values(names))
	if slices.Equal(names, p.last) {
		return nil, false
	}
	before := p.last
	p.last = names
	return before, true
}

// DefinitionAccess is one template's definition beside whether the owner accepted it as it is.
type DefinitionAccess struct {
	Definition widget.Definition
	Accepted   bool
}

// definitionAccess is the definition of plugin's template id with whether it is accepted now.
func (w *Workspace) definitionAccess(plugin, id string) (DefinitionAccess, bool) {
	d, ok := w.definition(plugin, id)
	if !ok {
		return DefinitionAccess{}, false
	}
	return DefinitionAccess{Definition: d, Accepted: w.widgets.DefinitionAccepted(d.Holder) == d.Hash}, true
}
