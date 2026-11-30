package workspace

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/agent"
	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/kinds"
	"github.com/efuturetoday/nocturn/internal/permtree"
)

// The owner reads and edits the permission tree from a terminal without opening the workspace
// (`nocturn perms`, `nocturn remote`), as `nocturn agent accept` does: on the folder, beside a daemon
// that may hold it open. What such a command can know of the tree is the half code decides, the
// built-in tools and the sub-agents' tools of the agents folder, with the stored rules over it. The
// tools of plugins and MCP servers exist only once discovery has run them, so a rule on one of those
// is checked for its shape and its extension's folder and shown as stored (View.Unplaced); a running
// daemon (Workspace.PermissionView) shows them placed.
//
// Every edit reads permissions.json again just before it writes, validates through permtree (Encode
// refuses what Rule.Validate refuses) and writes atomically. The daemon reads the change at its next
// reload, which is also when it publishes a tree that has the rules on its plugin and MCP nodes.

// offlineTree is the tree the folder alone can build: the built-in tools and one sub-agent tool per
// declared agent, under rules.
func offlineTree(dir string, rules []permtree.Rule) (*permtree.Tree, error) {
	k, err := kinds.New(gateKindSpecs()...)
	if err != nil {
		return nil, err
	}
	b := newLayerBuilder(k)
	for _, name := range slices.Sorted(maps.Keys(builtinTools)) {
		b.builtin(name)
	}
	for _, name := range agentNamesIn(dir) {
		if _, taken := builtinTools[name]; !taken {
			b.subAgent(name)
		}
	}
	l, err := b.build()
	if err != nil {
		return nil, err
	}
	return permtree.New(l.nodes, rules, l.defaults)
}

// agentNamesIn lists the agents declared in a workspace folder, sorted.
func agentNamesIn(dir string) []string {
	var diag agentkit.Diagnostics
	var names []string
	for _, a := range agent.Discover(filepath.Join(dir, "agents"), &diag).All() {
		names = append(names, a.Name)
	}
	slices.Sort(names)
	return names
}

// extensionNamesIn lists the extension folders of a workspace folder, sorted.
func extensionNamesIn(dir string) []string {
	entries, err := os.ReadDir(filepath.Join(dir, extension.Dir))
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)
	return names
}

// storedRulesIn reads a folder's permissions.json. A missing file is no rules: showing is harmless.
func storedRulesIn(dir string) ([]permtree.Rule, error) {
	rules, err := readRules(filepath.Join(dir, permissionsFile))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", permissionsFile, err)
	}
	return rules, nil
}

// requireStored refuses to edit a workspace that has never been opened with the permission tree: its
// first open carries what decided before into the tree, which a permissions.json written first would
// stop (the reason AcceptAgentIn gives).
func requireStored(dir string) error {
	if _, err := os.Stat(filepath.Join(dir, permissionsFile)); errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%s has no %s yet; open the workspace once (nocturn, or nocturn serve) so what it "+
			"had before is carried over, then edit", dir, permissionsFile)
	}
	return nil
}

// PermissionViewIn renders a workspace folder's tree for the holders at now, as far as the folder
// alone can build it (see above). The stored rules on nodes only a running daemon knows come back in
// View.Unplaced.
func PermissionViewIn(dir string, holders []permtree.Holder, now time.Time) (permtree.View, error) {
	rules, err := storedRulesIn(dir)
	if err != nil {
		return permtree.View{}, err
	}
	t, err := offlineTree(dir, rules)
	if err != nil {
		return permtree.View{}, err
	}
	return t.View(holders, now), nil
}

// StoredHolders lists the holders named by a folder's stored rules and by its agents, sorted: the
// columns a view of one node across every holder has to show. Chat and voice are always among them;
// a chat's own timed columns are folded into chat.
func StoredHolders(dir string) ([]permtree.Holder, error) {
	rules, err := storedRulesIn(dir)
	if err != nil {
		return nil, err
	}
	seen := map[permtree.Holder]bool{permtree.Chat: true, permtree.Voice: true}
	for _, name := range agentNamesIn(dir) {
		seen[permtree.Agent(name)] = true
	}
	for _, r := range rules {
		if !isChat(r.Holder) {
			seen[r.Holder] = true
		}
	}
	out := make([]permtree.Holder, 0, len(seen))
	for h := range seen {
		out = append(out, h)
	}
	slices.Sort(out)
	return out, nil
}

// AgentNamesIn lists the agents a workspace folder declares, for resolving a holder's name.
func AgentNamesIn(dir string) []string { return agentNamesIn(dir) }

// place checks that an owner's rule has somewhere to sit: a built-in tool or one of its groups that
// exists, a node under an extension whose folder is there, or a secret's shape. It returns the node
// when it is a built-in tool the tree has, so the caller can check the target against its type.
func place(dir string, t *permtree.Tree, node, target string) (permtree.Node, bool, error) {
	segs := strings.Split(node, "/")
	switch segs[0] {
	case permtree.GroupBuiltin:
		if n, ok := t.Node(node); ok {
			if target != "" && n.Target == "" {
				return n, true, fmt.Errorf("%s has no targets (it is decided by its name), so a target pattern %q has no place", node, target)
			}
			if target != "" {
				if err := n.Target.ValidatePattern(target); err != nil {
					return n, true, err
				}
			}
			return n, true, nil
		}
		if node == permtree.GroupBuiltin {
			return permtree.Node{}, false, targetOnGroup(node, target)
		}
		return permtree.Node{}, false, fmt.Errorf("no built-in tool %q (nocturn perms show lists them)", node)
	case permtree.GroupPlugin, permtree.GroupMCP:
		if len(segs) < 2 {
			return permtree.Node{}, false, targetOnGroup(node, target)
		}
		if !slices.Contains(extensionNamesIn(dir), segs[1]) {
			return permtree.Node{}, false, fmt.Errorf("no extension %q in %s", segs[1], filepath.Join(dir, extension.Dir))
		}
		if len(segs) == 2 {
			return permtree.Node{}, false, targetOnGroup(node, target)
		}
	}
	return permtree.Node{}, false, nil
}

func targetOnGroup(node, target string) error {
	if target != "" {
		return fmt.Errorf("%s is a group; target patterns sit under a tool", node)
	}
	return nil
}

// folderPlaces is where an owner's rule can sit as the folder alone knows it (place).
type folderPlaces struct {
	dir  string
	tree *permtree.Tree
}

// Placement implements places.
func (f folderPlaces) Placement(node, target string) (permtree.Node, bool, error) {
	return place(f.dir, f.tree, node, target)
}

// SetRuleIn stores the owner's rule for holder at node (and target) in a workspace folder, replacing
// the one at that place, and returns it with a warning when the cell does not mean what it seems
// to. It refuses what the running workspace's SetRule refuses (ownerSet), and nothing is written then.
func SetRuleIn(dir string, h permtree.Holder, node, target string, cell permtree.Cell, lock bool) (permtree.Rule, string, error) {
	r := ownerRule(h, node, target, cell, lock)
	if err := requireStored(dir); err != nil {
		return r, "", err
	}
	rules, err := storedRulesIn(dir)
	if err != nil {
		return r, "", err
	}
	t, err := offlineTree(dir, rules)
	if err != nil {
		return r, "", err
	}
	next, warn, err := ownerSet(rules, folderPlaces{dir, t}, r, time.Now())
	if err != nil {
		return r, "", err
	}
	return r, warn, writeChecked(dir, next)
}

// ClearRuleIn drops the stored rule of holder at node and target in a workspace folder, reporting
// whether there was one. What is there afterwards is what lies above it: the defaults.
func ClearRuleIn(dir string, h permtree.Holder, node, target string) (bool, error) {
	if err := requireStored(dir); err != nil {
		return false, err
	}
	rules, err := storedRulesIn(dir)
	if err != nil {
		return false, err
	}
	next, had, err := ownerClear(rules, h, node, target)
	if err != nil || !had {
		return false, err
	}
	return true, writeChecked(dir, next)
}

// RemoteAllowIn gives a remote device the named tools: a built-in tool by its name, any other by its
// node ("mcp/portainer/deploy_stack"). A built-in tool gets the cell its Kind gives an unwatched
// caller, as accepting an agent's request does (ask where such a caller asked, allow where it ran
// free, a tool with targets on "*"); any other tool asks, as an MCP server's tool does in a chat. It
// replaces what the device had at those tools and returns what it stored.
func RemoteAllowIn(dir, device string, toolNames []string) ([]permtree.Rule, error) {
	if err := requireStored(dir); err != nil {
		return nil, err
	}
	if len(toolNames) == 0 {
		return nil, errors.New("name at least one tool")
	}
	rules, err := storedRulesIn(dir)
	if err != nil {
		return nil, err
	}
	t, err := offlineTree(dir, rules)
	if err != nil {
		return nil, err
	}
	k, err := kinds.New(gateKindSpecs()...)
	if err != nil {
		return nil, err
	}
	h := permtree.Remote(device)
	var accepted []permtree.Rule
	for _, name := range toolNames {
		if !strings.Contains(name, "/") {
			name = permtree.GroupBuiltin + "/" + name
		}
		_, builtin, err := place(dir, t, name, "")
		if err != nil {
			return nil, err
		}
		if strings.Count(name, "/") < 2 && !builtin {
			return nil, fmt.Errorf("%s is a group, name a tool", name)
		}
		r := permtree.Rule{Node: name, Holder: h, Cell: permtree.Ask, Source: permtree.SourceOwner}
		if builtin {
			r = acceptedRule(k, "", strings.TrimPrefix(name, permtree.GroupBuiltin+"/"), permtree.SourceOwner)
			r.Holder = h
		}
		if err := r.Validate(); err != nil {
			return nil, err
		}
		accepted = append(accepted, r)
	}
	return accepted, writeChecked(dir, withAccepted(rules, accepted))
}

// writeChecked builds the tree over the rules, which refuses what the tree refuses, and writes them.
func writeChecked(dir string, rules []permtree.Rule) error {
	if _, err := offlineTree(dir, rules); err != nil {
		return err
	}
	return writeRules(filepath.Join(dir, permissionsFile), rules)
}

// PermissionView is the running workspace's tree rendered for its holders at now: the chat and voice
// columns, each declared agent, each paired device that calls tools as a remote agent (Host.
// RemoteDevices, whether or not anything is set for it yet) and every holder the stored rules name.
// It is the tree the daemon decides by, with the plugins' and MCP servers' tools placed.
func (w *Workspace) PermissionView(now time.Time) (permtree.View, error) {
	st := w.perms.cur.Load()
	if st.tree == nil {
		return permtree.View{}, fmt.Errorf("%s cannot be used: %w", permissionsFile, st.broken)
	}
	w.perms.mu.Lock()
	rules := slices.Clone(w.perms.rules)
	w.perms.mu.Unlock()
	seen := map[permtree.Holder]bool{permtree.Chat: true, permtree.Voice: true}
	for _, a := range w.snapshot().agents.All() {
		seen[permtree.Agent(a.Name)] = true
	}
	if w.remoteDevices != nil {
		for _, id := range w.remoteDevices() {
			if h := permtree.Remote(id); h.Validate() == nil {
				seen[h] = true
			}
		}
	}
	for _, r := range rules {
		if !isChat(r.Holder) {
			seen[r.Holder] = true
		}
	}
	holders := make([]permtree.Holder, 0, len(seen))
	for h := range seen {
		holders = append(holders, h)
	}
	slices.Sort(holders)
	return st.tree.View(holders, now), nil
}
