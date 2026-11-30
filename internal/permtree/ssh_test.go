package permtree_test

import (
	"slices"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/internal/permtree"
)

// An ssh tool's node: a chat asks on every host and command by default, the owner allows read-only
// commands on one host, and every target of a call is one host with one command.
func TestSSHTargets(t *testing.T) {
	const node = "builtin/ssh_exec"
	nodes := []permtree.Node{{ID: node, Target: permtree.SSH}}
	defaults := permtree.Table{{Node: node, Target: "*", Chat: permtree.Ask}}
	rules := []permtree.Rule{
		{Node: node, Target: "fw.home.example docker ps *", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.SourceOwner},
		{Node: node, Target: "fw.home.example systemctl status *", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.SourceOwner},
		{Node: node, Target: "* rm *", Holder: permtree.Chat, Cell: permtree.Off, Source: permtree.SourceOwner},
	}
	tree := mustTree(t, nodes, rules, defaults)
	now := time.Now()
	for target, want := range map[string]permtree.Cell{
		"admin@fw.home.example docker ps -a":           permtree.Allow,
		"admin@fw.home.example systemctl status nginx": permtree.Allow,
		"admin@fw.home.example systemctl stop nginx":   permtree.Ask,
		"admin@fw.home.example docker rm -f web":       permtree.Ask,
		"admin@nas.home.example docker ps":             permtree.Ask,
		"admin@fw.home.example rm -rf /":               permtree.Off,
		"admin@fw.home.example docker ps ';' rm -rf /": permtree.Allow, // ";" and "rm" are docker's arguments
		"admin@fw.home.example docker ps; rm -rf /":    permtree.Ask,   // no target a tool would build: only "*" covers it
	} {
		if got := tree.Decide(permtree.InChat("c1"), node, []string{target}, now); got != want {
			t.Errorf("Decide(%q) = %s, want %s", target, got, want)
		}
	}

	// An answer may widen to the command's first words, never to every command.
	q := permtree.Question{Holder: permtree.InChat("c1"), Node: node, Target: "admin@fw.home.example systemctl restart nginx"}
	r, ok, err := tree.RuleFor(q, permtree.Answer{Choice: permtree.Always, Widen: "admin@fw.home.example systemctl restart *"}, now, time.Hour)
	if err != nil || !ok || r.Target != "admin@fw.home.example systemctl restart *" {
		t.Fatalf("RuleFor widened = %+v, %v, %v", r, ok, err)
	}
	if _, _, err := tree.RuleFor(q, permtree.Answer{Choice: permtree.Always, Widen: "admin@fw.home.example *"}, now, time.Hour); err == nil {
		t.Error("an answer widened to every command")
	}
	if got := permtree.SSH.Widen(q.Target); !slices.Contains(got, "admin@fw.home.example systemctl restart *") {
		t.Errorf("Widen = %q", got)
	}

	// The owner's pattern is checked when it is placed.
	if _, _, err := tree.Placement(node, "fw.home.example"); err == nil {
		t.Error("a pattern without a command was placed")
	}
	if _, _, err := tree.Placement(node, "fw.home.example docker ps; id"); err == nil {
		t.Error("a pattern a shell would interpret was placed")
	}
	if _, _, err := tree.Placement(node, "fw.home.example docker ps *"); err != nil {
		t.Errorf("Placement: %v", err)
	}
}

func TestPatternsMayHoldSpacesButNoControlCharacters(t *testing.T) {
	ok := permtree.Rule{Node: "builtin/ssh_exec", Target: "fw.example docker ps *", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.SourceOwner}
	if err := ok.Validate(); err != nil {
		t.Errorf("Validate: %v", err)
	}
	for _, target := range []string{"fw.example docker\nps", " fw.example *", "fw.example * ", "a\x00b"} {
		r := ok
		r.Target = target
		if err := r.Validate(); err == nil {
			t.Errorf("Validate(%q) succeeded", target)
		}
	}
}
