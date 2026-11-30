package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/efuturetoday/nocturn/internal/auth"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/view"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// `nocturn perms show|set|clear` and `nocturn remote allow|show` — the workspace's permission tree,
// read and edited from the terminal. Like `nocturn agent`, they work on the workspace folder and not
// through a daemon: editing is the owner's, and holding the folder is holding the workspace. A running
// daemon reads a change at its next reload (`nocturn reload`, or --reload here); there is no watcher
// on permissions.json, for the reason reload.go gives for the other folders.
//
// What a command can show without a daemon is the half of the tree code decides (the built-in tools,
// the agents' tools); a rule on a plugin's or an MCP server's tool is listed as stored, and placed
// only in a daemon's own view (the terminal UI's inspector shows that one).

func permsUsage(w io.Writer) {
	fmt.Fprint(w, `usage: nocturn perms show [--holder H] [--node N] [--all] [-w workspace]
       nocturn perms set <holder> <node> [target] allow|ask|off [--lock] [--reload] [-w workspace]
       nocturn perms clear <holder> <node> [target] [--reload] [-w workspace]

show    the tree as text: per holder (default chat) every tool and target pattern that holder has or
        that was set for it, the cell that decides there and where the cell comes from (set, inherited,
        default, timed, locked); --node N shows one node, or a group such as mcp/portainer, across all
        holders; --all adds the places that are off by default
set     the owner's rule, replacing the one at that place; --lock keeps answers from allowing there
clear   drop the rule at that place; what lies above it decides again

holders  chat   agent:<name>   remote:<device id or name>   voice   ext:<name>
nodes    a built-in tool (file_write, or builtin/file_write), mcp/<server>/<tool>, plugin/<name>/<tool>,
         or a group of them (mcp/<server>)
targets  a pattern under a tool that takes one (hosts, paths, addresses); allow on a tool covers no
         target, so allow on "*" to allow every one
`)
}

func remoteUsage(w io.Writer) {
	fmt.Fprint(w, `usage: nocturn remote allow <device> <tool>... [--reload] [-w workspace]
       nocturn remote show <device> [-w workspace]

allow   give a paired device (by id or name) the tools: a built-in tool by its name, any other by its
        node (mcp/<server>/<tool>). Each gets the cell its Kind gives an unwatched caller, as accepting
        an agent does: ask where such a caller asks, allow where it runs free, ask for an MCP tool.
        Fine-tune with nocturn perms set remote:<device> <node> allow|ask|off.
show    what the device has
`)
}

func cmdPerms(args []string) int {
	if len(args) == 0 || !slices.Contains([]string{"show", "set", "clear"}, args[0]) {
		permsUsage(os.Stderr)
		return 2
	}
	sub := args[0]
	fs := flag.NewFlagSet("perms "+sub, flag.ContinueOnError)
	wsName := workspaceFlag(fs)
	fs.Usage = func() { permsUsage(os.Stderr) }
	holder := fs.String("holder", "chat", "show: the holder's column")
	node := fs.String("node", "", "show: one node across all holders")
	all := fs.Bool("all", false, "show: include places that are off by default")
	lock := fs.Bool("lock", false, "set: keep answers from allowing at this place and below")
	reload, addr := reloadFlags(fs)
	pos, code, done := parseArgs(fs, args[1:])
	if done {
		return code
	}
	dir := filepath.Join(wsRoot, *wsName)
	env := &holderEnv{dir: dir, devices: loadDevices}
	switch sub {
	case "show":
		if len(pos) != 0 {
			permsUsage(os.Stderr)
			return 2
		}
		return permsShow(os.Stdout, env, *holder, *node, *all)
	case "set":
		return permsSet(os.Stdout, env, *wsName, pos, *lock, *reload, *addr)
	default:
		return permsClear(os.Stdout, env, *wsName, pos, *reload, *addr)
	}
}

func reloadFlags(fs *flag.FlagSet) (reload *bool, addr *string) {
	reload = fs.Bool("reload", false, "tell the running daemon to read the change now (nocturn reload)")
	addr = fs.String("addr", ":8080", "address of the running daemon, for --reload")
	return reload, addr
}

// holderEnv is what a holder's name is resolved against: the workspace's agents and the device
// registry. devices is read only when a remote device is named.
type holderEnv struct {
	dir     string
	devices func() ([]auth.Device, error)
}

func loadDevices() ([]auth.Device, error) {
	s, err := auth.New(devicePath)
	if err != nil {
		return nil, err
	}
	return s.List(), nil
}

// parseHolder turns what a person types into a holder of the tree: chat, voice, agent:<name>,
// remote:<device id or name> (resolved by the device registry to the id the tree is keyed by) or
// ext:<name>. A chat's own column is not one: it holds only the answers "for a while".
func parseHolder(env *holderEnv, s string) (permtree.Holder, error) {
	switch kind, name, _ := strings.Cut(s, ":"); {
	case s == "chat" || s == "voice":
		return permtree.Holder(s), nil
	case kind == "chat" && name != "":
		return "", fmt.Errorf("%s: a chat's own column holds only what its answers set for a while; set chat for every chat", s)
	case kind == "agent" && name != "":
		if !slices.Contains(workspace.AgentNamesIn(env.dir), name) {
			return "", fmt.Errorf("%s: no agent %q in %s", s, name, filepath.Join(env.dir, "agents"))
		}
		return permtree.Agent(name), nil
	case kind == "remote" && name != "":
		d, err := resolveDevice(env, name)
		if err != nil {
			return "", err
		}
		return permtree.Remote(d.ID), nil
	case kind == "ext" && name != "":
		return permtree.Extension(name), nil
	}
	return "", fmt.Errorf("%q is not a holder: chat, voice, agent:<name>, remote:<device id or name>, ext:<name>", s)
}

// resolveDevice finds a paired device by its id, or else by its name when one device has it.
func resolveDevice(env *holderEnv, ref string) (auth.Device, error) {
	devs, err := env.devices()
	if err != nil {
		return auth.Device{}, fmt.Errorf("device registry: %w", err)
	}
	for _, d := range devs {
		if d.ID == ref {
			return d, nil
		}
	}
	var named []auth.Device
	for _, d := range devs {
		if d.Name == ref {
			named = append(named, d)
		}
	}
	switch len(named) {
	case 1:
		return named[0], nil
	case 0:
		return auth.Device{}, fmt.Errorf("no paired device %q (by id or name) in %s", ref, devicePath)
	}
	ids := make([]string, len(named))
	for i, d := range named {
		ids[i] = d.ID
	}
	return auth.Device{}, fmt.Errorf("%d devices are called %q (%s): name one by its id", len(named), ref, strings.Join(ids, ", "))
}

// parseNode accepts a built-in tool by its bare name.
func parseNode(s string) string {
	if s != "" && !strings.Contains(s, "/") && s != "builtin" {
		return "builtin/" + s
	}
	return s
}

// splitPlace reads <holder> <node> [target] from positionals, after n trailing words have been taken.
func splitPlace(env *holderEnv, pos []string) (h permtree.Holder, node, target string, err error) {
	if len(pos) < 2 || len(pos) > 3 {
		return "", "", "", fmt.Errorf("want <holder> <node> [target]")
	}
	if h, err = parseHolder(env, pos[0]); err != nil {
		return "", "", "", err
	}
	node = parseNode(pos[1])
	if len(pos) == 3 {
		target = pos[2]
	}
	return h, node, target, nil
}

func permsSet(out io.Writer, env *holderEnv, ws string, pos []string, lock, reload bool, addr string) int {
	if len(pos) < 3 {
		permsUsage(os.Stderr)
		return 2
	}
	cell, err := permtree.ParseCell(pos[len(pos)-1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "perms set:", err)
		return 2
	}
	h, node, target, err := splitPlace(env, pos[:len(pos)-1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "perms set:", err)
		return 2
	}
	r, warn, err := workspace.SetRuleIn(env.dir, h, node, target, cell, lock)
	if err != nil {
		fmt.Fprintln(os.Stderr, "perms set:", err)
		return 1
	}
	locked := ""
	if r.Locked {
		locked = ", locked"
	}
	fmt.Fprintf(out, "%s: %s%s -> %s%s\n", r.Holder, r.Node, targetSuffix(r.Target), r.Cell, locked)
	if warn != "" {
		fmt.Fprintln(out, "note:", warn)
	}
	return afterEdit(out, ws, reload, addr)
}

func permsClear(out io.Writer, env *holderEnv, ws string, pos []string, reload bool, addr string) int {
	h, node, target, err := splitPlace(env, pos)
	if err != nil {
		fmt.Fprintln(os.Stderr, "perms clear:", err)
		return 2
	}
	had, err := workspace.ClearRuleIn(env.dir, h, node, target)
	if err != nil {
		fmt.Fprintln(os.Stderr, "perms clear:", err)
		return 1
	}
	if !had {
		fmt.Fprintf(out, "%s has no rule at %s%s; nothing to clear.\n", h, node, targetSuffix(target))
		return 0
	}
	fmt.Fprintf(out, "%s: %s%s cleared; what lies above decides again\n", h, node, targetSuffix(target))
	return afterEdit(out, ws, reload, addr)
}

// afterEdit says how the change reaches a running daemon, or asks it to.
func afterEdit(out io.Writer, ws string, reload bool, addr string) int {
	if reload {
		return cmdReload(addr, ws)
	}
	fmt.Fprintf(out, "\nA running daemon reads this at its next reload: nocturn reload -w %s\n", ws)
	return 0
}

func targetSuffix(target string) string {
	if target == "" {
		return ""
	}
	return " [" + target + "]"
}

func permsShow(out io.Writer, env *holderEnv, holder, node string, all bool) int {
	if node != "" {
		return permsShowNode(out, env, parseNode(node))
	}
	h, err := parseHolder(env, holder)
	if err != nil {
		fmt.Fprintln(os.Stderr, "perms show:", err)
		return 2
	}
	v, err := workspace.PermissionViewIn(env.dir, []permtree.Holder{h}, time.Now())
	if err != nil {
		fmt.Fprintln(os.Stderr, "perms show:", err)
		return 1
	}
	writeColumn(out, view.PermissionColumns(v, all)[0], env.label(h), v.Unplaced)
	return 0
}

// label is a holder as shown: a remote device with its name beside its id.
func (e *holderEnv) label(h permtree.Holder) string {
	id, ok := strings.CutPrefix(string(h), "remote:")
	if !ok || e.devices == nil {
		return string(h)
	}
	if devs, err := e.devices(); err == nil {
		for _, d := range devs {
			if d.ID == id && d.Name != "" {
				return fmt.Sprintf("%s (%s)", h, d.Name)
			}
		}
	}
	return string(h)
}

func writeColumn(out io.Writer, c view.PermissionColumn, label string, unplaced []permtree.Rule) {
	fmt.Fprintf(out, "%s: %d allow, %d ask, %d off\n", label, c.Allow, c.Ask, c.Off)
	if len(c.Rows) == 0 {
		fmt.Fprintln(out, "  (nothing: every tool is off for it; --all lists them)")
	}
	for _, r := range c.Rows {
		fmt.Fprintf(out, "  %-40s %-6s %s\n", r.Node+targetSuffix(r.Target), r.Cell, r.Where)
	}
	var stored []permtree.Rule
	for _, r := range unplaced {
		if string(r.Holder) == strings.Fields(label)[0] {
			stored = append(stored, r)
		}
	}
	writeStored(out, stored)
}

func writeStored(out io.Writer, rules []permtree.Rule) {
	if len(rules) == 0 {
		return
	}
	fmt.Fprintln(out, "\nstored, on a node only a running daemon knows (plugin and MCP tools):")
	for _, r := range rules {
		lock := ""
		if r.Locked {
			lock = ", locked"
		}
		fmt.Fprintf(out, "  %-40s %-6s %s by %s%s\n", r.Node+targetSuffix(r.Target), r.Cell, r.Holder, r.Source, lock)
	}
}

// permsShowNode shows one node, or a group, across every holder: the ones the folder names (chat,
// voice, its agents, whatever the stored rules say) and the paired devices.
func permsShowNode(out io.Writer, env *holderEnv, node string) int {
	holders, err := workspace.StoredHolders(env.dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "perms show:", err)
		return 1
	}
	if devs, err := env.devices(); err == nil {
		for _, d := range devs {
			if h := permtree.Remote(d.ID); !slices.Contains(holders, h) {
				holders = append(holders, h)
			}
		}
	}
	v, err := workspace.PermissionViewIn(env.dir, holders, time.Now())
	if err != nil {
		fmt.Fprintln(os.Stderr, "perms show:", err)
		return 1
	}
	type place struct{ node, target string }
	type held struct {
		holder string
		row    view.PermissionRow
	}
	var order []place
	at := map[place][]held{}
	for _, col := range view.PermissionColumns(v, true) {
		for _, r := range col.Rows {
			if r.Node != node && !strings.HasPrefix(r.Node, node+"/") {
				continue
			}
			p := place{r.Node, r.Target}
			if _, seen := at[p]; !seen {
				order = append(order, p)
			}
			at[p] = append(at[p], held{env.label(permtree.Holder(col.Holder)), r})
		}
	}
	var stored []permtree.Rule
	for _, r := range v.Unplaced {
		if r.Node == node || strings.HasPrefix(r.Node, node+"/") {
			stored = append(stored, r)
		}
	}
	if len(order) == 0 && len(stored) == 0 {
		fmt.Fprintf(os.Stderr, "perms show: no node %q (nocturn perms show --all lists the tools)\n", node)
		return 1
	}
	for _, p := range order {
		fmt.Fprintln(out, p.node+targetSuffix(p.target))
		for _, h := range at[p] {
			fmt.Fprintf(out, "  %-40s %-6s %s\n", h.holder, h.row.Cell, h.row.Where)
		}
	}
	writeStored(out, stored)
	return 0
}

func cmdRemote(args []string) int {
	if len(args) == 0 || (args[0] != "allow" && args[0] != "show") {
		remoteUsage(os.Stderr)
		return 2
	}
	sub := args[0]
	fs := flag.NewFlagSet("remote "+sub, flag.ContinueOnError)
	wsName := workspaceFlag(fs)
	fs.Usage = func() { remoteUsage(os.Stderr) }
	reload, addr := reloadFlags(fs)
	pos, code, done := parseArgs(fs, args[1:])
	if done {
		return code
	}
	dir := filepath.Join(wsRoot, *wsName)
	env := &holderEnv{dir: dir, devices: loadDevices}
	switch {
	case sub == "allow" && len(pos) >= 2:
		return remoteAllow(os.Stdout, env, *wsName, pos[0], pos[1:], *reload, *addr)
	case sub == "show" && len(pos) == 1:
		return remoteShow(os.Stdout, env, pos[0])
	}
	remoteUsage(os.Stderr)
	return 2
}

func remoteAllow(out io.Writer, env *holderEnv, ws, device string, toolNames []string, reload bool, addr string) int {
	d, err := resolveDevice(env, device)
	if err != nil {
		fmt.Fprintln(os.Stderr, "remote allow:", err)
		return 1
	}
	rules, err := workspace.RemoteAllowIn(env.dir, d.ID, toolNames)
	if err != nil {
		fmt.Fprintln(os.Stderr, "remote allow:", err)
		return 1
	}
	fmt.Fprintf(out, "allowed for %s (%s):\n", d.Name, permtree.Remote(d.ID))
	for _, r := range rules {
		fmt.Fprintf(out, "  %-40s %s\n", strings.TrimPrefix(r.Node, "builtin/")+targetSuffix(r.Target), r.Cell)
	}
	return afterEdit(out, ws, reload, addr)
}

func remoteShow(out io.Writer, env *holderEnv, device string) int {
	d, err := resolveDevice(env, device)
	if err != nil {
		fmt.Fprintln(os.Stderr, "remote show:", err)
		return 1
	}
	h := permtree.Remote(d.ID)
	v, err := workspace.PermissionViewIn(env.dir, []permtree.Holder{h}, time.Now())
	if err != nil {
		fmt.Fprintln(os.Stderr, "remote show:", err)
		return 1
	}
	fmt.Fprintf(out, "%s, class %s\n", d.Name, d.Class)
	col := view.PermissionColumns(v, false)[0]
	writeColumn(out, col, string(h), v.Unplaced)
	if len(col.Rows) == 0 {
		fmt.Fprintf(out, "\nnocturn remote allow %s <tool>... gives it tools.\n", device)
	}
	return 0
}
