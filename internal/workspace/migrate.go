package workspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"

	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/frontmatter"
	"github.com/efuturetoday/nocturn/internal/permtree"
)

// This file carries what decided before the permission tree into it, on the first open of a
// workspace with the tree: the remembered answers of grants.json, the agents' tools: and autonomy:,
// and the exposure of mcp-server.json. Each step is idempotent and logged, and a file it carried over
// is kept as <name>.migrated until the next release, which removes this file with them.

// The files the tree replaces.
const (
	legacyGrantsFile = "grants.json"
	legacyRemoteFile = "mcp-server.json"
	migratedSuffix   = ".migrated"
)

// migrate runs every step. The agents' requests are carried over only when the workspace has no
// permissions.json yet, the one moment they were what decided: an agent declared afterwards asks
// for its tools and has none until the owner accepts them.
func (w *Workspace) migrate(remoteDevices func() []string) {
	log := w.log.With("component", "permissions")
	_, err := os.Stat(filepath.Join(w.dir, permissionsFile))
	first := errors.Is(err, os.ErrNotExist)
	if first {
		w.migrateAgents()
	}
	w.migrateGrants()
	if remoteDevices != nil {
		w.migrateRemote(remoteDevices())
	} else if _, err := os.Stat(filepath.Join(w.dir, legacyRemoteFile)); err == nil {
		log.Info(legacyRemoteFile+" is carried into the remote devices' columns by the daemon, which knows them",
			"action", "start `nocturn serve` once")
	}
	if first {
		// The file exists from now on, so the agents' requests are never accepted on their own again.
		if err := w.perms.change(func(rs []permtree.Rule) []permtree.Rule { return rs }); err != nil {
			log.Error("could not write the permission tree", "err", err)
		}
	}
}

// migrateGrants carries grants.json into the chat column: every remembered "always" on a Kind and a
// target becomes Allow on each built-in tool of that Kind for that target. A grant on a tool's name
// alone was a remote agent's first use, which a remote device does not keep: agents and remote
// devices lose what they borrowed from the shared pool.
func (w *Workspace) migrateGrants() {
	log := w.log.With("component", "permissions", "from", legacyGrantsFile)
	path := filepath.Join(w.dir, legacyGrantsFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	var grants []gate.Grant
	if err == nil {
		err = json.Unmarshal(data, &grants)
	}
	if err != nil {
		log.Error("cannot be read, nothing is carried over; it stays where it is", "err", err)
		return
	}
	var rules []permtree.Rule
	for _, g := range grants {
		var tools []string
		for name, kind := range builtinTools {
			if spec, ok := w.kinds.Spec(kind); ok && kind == g.Kind && spec.Target != "" {
				tools = append(tools, name)
			}
		}
		if len(tools) == 0 || g.Target == "" {
			log.Info("dropped a grant no chat had asked for", "kind", g.Kind, "target", g.Target)
			continue
		}
		slices.Sort(tools)
		for _, name := range tools {
			r := permtree.Rule{Node: permtree.GroupBuiltin + "/" + name, Target: g.Target, Holder: permtree.Chat,
				Cell: permtree.Allow, Source: permtree.MigratedFrom(legacyGrantsFile)}
			if err := r.Validate(); err != nil {
				log.Warn("dropped a grant the tree cannot hold", "kind", g.Kind, "target", g.Target, "err", err)
				break
			}
			rules = append(rules, r)
		}
	}
	w.carry(log, path, rules)
}

// migrateAgents carries each declared agent's tools: into its column as rules the owner accepted:
// the Kind's unattended rule per requested tool, Ask where an unwatched run asked and Allow where it
// allowed. An agent that was strict (autonomy: strict, or none) had nobody to ask, so its Ask cells
// become Off: no agent asks now where it was refused before, and none loses what it could do.
func (w *Workspace) migrateAgents() {
	log := w.log.With("component", "permissions", "from", "tools:")
	var rules []permtree.Rule
	for _, a := range w.snapshot().agents.All() {
		guarded := legacyAutonomy(filepath.Join(w.dir, "agents", a.Name, "agent.md")) == "guarded"
		for _, tool := range requestedTools(a) {
			r := acceptedRule(w.kinds, a.Name, tool, permtree.MigratedFrom("tools:"))
			if r.Cell == permtree.Ask && !guarded {
				r.Cell = permtree.Off
			}
			rules = append(rules, r)
		}
		log.Info("carried an agent's tools into its column", "agent", a.Name, "guarded", guarded)
	}
	w.carry(log, "", rules)
}

// legacyAutonomy reads the autonomy: an agent.md declares, "" when it declares none or cannot be read.
func legacyAutonomy(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var fm struct {
		Autonomy string `yaml:"autonomy"`
	}
	if _, err := frontmatter.Decode(data, &fm); err != nil {
		return ""
	}
	return fm.Autonomy
}

// migrateRemote carries mcp-server.json into the column of every paired remote device: Ask on each
// tool it listed, as ADR-25 asked before each use. A remote device answers nothing itself, and an
// answer never sets Allow in its column, so it asks each time.
func (w *Workspace) migrateRemote(devices []string) {
	log := w.log.With("component", "permissions", "from", legacyRemoteFile)
	path := filepath.Join(w.dir, legacyRemoteFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	var cfg struct {
		Tools []string `json:"tools"`
	}
	if err == nil {
		err = json.Unmarshal(data, &cfg)
	}
	if err != nil {
		log.Error("cannot be read, nothing is carried over; it stays where it is", "err", err)
		return
	}
	known := w.snapshot().layer.tools
	var rules []permtree.Rule
	for _, name := range cfg.Tools {
		tn, ok := known[name]
		if !ok {
			log.Warn("dropped a listed tool this workspace does not have", "tool", name)
			continue
		}
		for _, dev := range devices {
			rules = append(rules, permtree.Rule{Node: tn.id, Holder: permtree.Remote(dev), Cell: permtree.Ask,
				Source: permtree.MigratedFrom(legacyRemoteFile)})
		}
	}
	if len(devices) == 0 {
		log.Info("no remote device is paired, so no column receives the listed tools", "tools", cfg.Tools)
	}
	w.carry(log, path, rules)
}

// carry stores rules (a rule already at a place for its holder stays as it is: carrying over twice
// changes nothing) and then moves the file it came from aside.
func (w *Workspace) carry(log *slog.Logger, from string, rules []permtree.Rule) {
	added := 0
	err := w.perms.change(func(rs []permtree.Rule) []permtree.Rule {
		for _, r := range rules {
			if !slices.ContainsFunc(rs, func(o permtree.Rule) bool { return samePlace(o, r) }) {
				rs = append(rs, r)
				added++
			}
		}
		return rs
	})
	if err != nil {
		log.Error("could not carry rules into the permission tree; nothing is moved", "err", err)
		return
	}
	if from == "" {
		log.Info("carried into the permission tree", "rules", added)
		return
	}
	if err := os.Rename(from, from+migratedSuffix); err != nil {
		log.Error("carried over, but the old file could not be moved aside", "err", err)
		return
	}
	log.Info(fmt.Sprintf("carried into the permission tree; the old file is kept as %s%s", filepath.Base(from), migratedSuffix), "rules", added)
}
