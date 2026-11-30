package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/efuturetoday/nocturn/internal/workspace"
)

// `nocturn agent show|accept <name>` — an agent's tools: is a request, and what it may do is its
// column of the workspace's permission tree, which holds nothing until the owner accepts. Until the
// app has a screen for that, this is where it is seen and accepted.
//
// Both work on the workspace folder, not through a daemon: accepting is the owner editing the tree,
// and holding the folder is holding the workspace. A running daemon reads the change at its next
// reload.
func cmdAgent(args []string) int {
	if len(args) == 0 || (args[0] != "show" && args[0] != "accept") {
		agentUsage(os.Stderr)
		return 2
	}
	sub := args[0]
	fs := flag.NewFlagSet("agent "+sub, flag.ContinueOnError)
	wsName := workspaceFlag(fs)
	fs.Usage = func() { agentUsage(os.Stderr) }
	pos, code, done := parseArgs(fs, args[1:])
	if done {
		return code
	}
	if len(pos) != 1 || strings.TrimSpace(pos[0]) == "" {
		agentUsage(os.Stderr)
		return 2
	}
	dir := filepath.Join(wsRoot, *wsName)
	if sub == "accept" {
		return agentAccept(os.Stdout, dir, *wsName, pos[0])
	}
	return agentShow(os.Stdout, dir, pos[0])
}

func agentUsage(w io.Writer) {
	fmt.Fprint(w, `usage: nocturn agent show <name> [-w workspace]
       nocturn agent accept <name> [-w workspace]

show    what the agent's tools: asks for beside what its column of the permission tree holds
accept  give the agent what it asks for: per tool the cell its Kind gives an unwatched run (ask
        where such a run asked, allow where it ran free); replaces what it had at those tools
`)
}

func agentShow(out io.Writer, dir, name string) int {
	acc, err := workspace.AgentAccessIn(dir, name)
	if err != nil {
		fmt.Fprintln(os.Stderr, "agent show:", err)
		return 1
	}
	fmt.Fprintf(out, "%s\n\n  %-18s %-10s %s\n", acc.Agent, "tool", "requested", "accepted")
	names := slices.Clone(acc.Requested)
	for tool := range acc.Accepted {
		if !slices.Contains(names, tool) {
			names = append(names, tool)
		}
	}
	slices.Sort(names)
	for _, tool := range names {
		requested := "-"
		if slices.Contains(acc.Requested, tool) {
			requested = "yes"
		}
		accepted := "off (nothing set)"
		if c, ok := acc.Accepted[tool]; ok {
			accepted = c.String()
		}
		fmt.Fprintf(out, "  %-18s %-10s %s\n", tool, requested, accepted)
	}
	if len(names) == 0 {
		fmt.Fprintln(out, "  (asks for nothing, has nothing: a pure reasoner)")
	}
	if len(acc.Pending) > 0 {
		fmt.Fprintf(out, "\n%d requested tool(s) not given; `nocturn agent accept %s` gives them.\n", len(acc.Pending), name)
	}
	return 0
}

func agentAccept(out io.Writer, dir, ws, name string) int {
	rules, err := workspace.AcceptAgentIn(dir, name)
	if err != nil {
		fmt.Fprintln(os.Stderr, "agent accept:", err)
		return 1
	}
	if len(rules) == 0 {
		fmt.Fprintf(out, "%s asks for no tools; nothing to accept.\n", name)
		return 0
	}
	fmt.Fprintf(out, "accepted for %s:\n", name)
	for _, r := range rules {
		target := ""
		if r.Target != "" {
			target = " [" + r.Target + "]"
		}
		fmt.Fprintf(out, "  %-24s %s\n", strings.TrimPrefix(r.Node, "builtin/")+target, r.Cell)
	}
	fmt.Fprintf(out, "\nA running daemon reads this at its next reload: nocturn reload -w %s\n", ws)
	return 0
}
