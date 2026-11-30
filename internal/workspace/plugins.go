package workspace

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/plugin"
)

// installPlugins discovers the plugins under <dir>/plugins and folds each one's tools into the
// workspace toolset (as top-level <plugin>_<tool> tools, refusing a name collision). A plugin's guest
// can only dispatch to the base tools its manifest lists — its cage — and every action it takes is
// decided in its own column and in the column of the holder it works for.
//
// What it does NOT do is bind credentials. A plugin declares them exactly as a skill or an MCP server
// does (extension.Decl), and every kind's declaration is registered in one place, by bindExtensions —
// so "the credential goes away when the thing that declared it does" is one rule with one
// implementation rather than a promise each kind keeps on its own.
//
// It returns the plugins it installed — held so the snapshot can close their guests when it retires,
// and so the UI can name them rather than count them.
//
// Each tool becomes a node of the permission tree (plugin/<plugin>/<tool>), and what the plugin's own
// code may reach is its column there, from the tools its manifest uses.
//
// A tool whose manifest maps no target gets a mapping proposed from its schema, logged and recorded in
// proposals for the owner, and is decided whole until one is accepted.
func (p pass) installPlugins(base, toolset, extra agentkit.ToolSet, nodes *layerBuilder, proposals map[string][]TargetProposal) ([]*plugin.Plugin, error) {
	plugins := plugin.Discover(filepath.Join(p.dir, extension.Dir), base, p.diag)

	var installed []*plugin.Plugin
	for _, pl := range plugins.All() {
		pts, err := pl.Tools()
		if err != nil {
			return nil, err
		}
		for _, t := range pts {
			n := t.Spec().Name
			if _, dup := toolset[n]; dup {
				return nil, fmt.Errorf("plugin %q tool %q collides with an existing tool", pl.Name(), n)
			}
			// The toolset is this pass's own map, built fresh and published only on success, so
			// writing into it early costs nothing if the pass then fails.
			toolset[n], extra[n] = t, t
			own := strings.TrimPrefix(n, pl.Name()+"_")
			nodes.plugin(pl.Name(), own, n, pl.Target(own).Type, pl.ReadOnly(own))
			nodes.mapped(n, pl.Target(own))
		}
		proposed := pl.Proposals()
		for _, own := range slices.Sorted(maps.Keys(proposed)) {
			p.propose(proposals, pl.Name(), own, proposed[own])
		}
		nodes.pluginUses(pl.Name(), pl.Uses(), pl.Manifest().DeclaredHosts())
		nodes.pluginProfile(pl.Name(), pl.Manifest().ProfileFields())
		pl.SetContext(p.pluginContext(pl))
		installed = append(installed, pl)
	}
	return installed, nil
}

// propose records a target mapping proposed for one tool of an extension, and says so in the log: the
// owner has a tool the tree can only decide whole, and a mapping that would let it decide per target.
func (p pass) propose(proposals map[string][]TargetProposal, ext, tool string, t extension.Target) {
	proposals[ext] = append(proposals[ext], TargetProposal{Tool: tool, Target: t})
	p.log.Info("a tool has no target mapping, so allowing it allows it whole; one is proposed, not applied",
		"extension", ext, "tool", tool, "type", t.Type, "args", t.Args)
}

// pluginNames lists installed plugins by name, sorted — the form Inventory reports.
func pluginNames(ps []*plugin.Plugin) []string {
	names := make([]string, 0, len(ps))
	for _, p := range ps {
		names = append(names, p.Name())
	}
	slices.Sort(names)
	return names
}

// pluginContext is what a plugin's code is handed on every call: its settings as their types (from
// the extension's config values, defaults put in), and the profile fields it declared that the owner
// granted its column, read at the call so a grant or a change of the profile counts at once.
func (p pass) pluginContext(pl *plugin.Plugin) func() plugin.Context {
	m := pl.Manifest()
	var settings map[string]any
	if schema, err := m.SettingsSchema(); err == nil && schema != nil {
		settings = schema.Typed(p.values[pl.Name()])
	}
	fields := m.ProfileFields()
	return func() plugin.Context {
		c := plugin.Context{Settings: settings}
		if len(fields) > 0 && p.granted != nil {
			c.Profile = p.granted(pl.Name(), fields)
		}
		return c
	}
}
