package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/tools"
)

// editDir is a workspace folder that has been opened once: a permissions.json, an extension folder
// and no agents.
func editDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, permissionsFile), []byte(`{"version":1,"rules":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "extensions", "portainer"), 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

var writeNotes = gate.Action{Tool: "file_write", Kind: tools.FileKind, Target: "notes/a.md"}

// What the owner sets from the terminal is read back by the store the daemon decides by, and nothing
// else changes: the round trip through permissions.json.
func TestPermEdit_RoundTripThroughTheStore(t *testing.T) {
	dir := editDir(t)
	a := permtree.Agent("scribe")
	if got := ruling(t, testPerms(t, dir, nil), a, writeNotes); got != "deny" {
		t.Fatalf("an agent has %s before anything is set, want deny", got)
	}
	if _, warn, err := SetRuleIn(dir, a, "builtin/file_write", "notes/*", permtree.Allow, false); err != nil || warn != "" {
		t.Fatalf("set: %v %q", err, warn)
	}
	p := testPerms(t, dir, nil)
	if got := ruling(t, p, a, writeNotes); got != "allow" {
		t.Errorf("notes/a.md = %s, want allow", got)
	}
	other := writeNotes
	other.Target = "secrets/a.md"
	if got := ruling(t, p, a, other); got != "deny" {
		t.Errorf("secrets/a.md = %s, want deny: the pattern covers notes only", got)
	}

	had, err := ClearRuleIn(dir, a, "builtin/file_write", "notes/*")
	if err != nil || !had {
		t.Fatalf("clear: %v %v", had, err)
	}
	if got := ruling(t, testPerms(t, dir, nil), a, writeNotes); got != "deny" {
		t.Errorf("after clear = %s, want deny", got)
	}
	if had, err := ClearRuleIn(dir, a, "builtin/file_write", "notes/*"); err != nil || had {
		t.Errorf("clearing nothing = %v %v, want false, nil", had, err)
	}
}

// A rule replaces the one at its place, and a lock is kept with the rule.
func TestPermEdit_SetReplacesAndLocks(t *testing.T) {
	dir := editDir(t)
	for _, c := range []permtree.Cell{permtree.Ask, permtree.Off} {
		if _, _, err := SetRuleIn(dir, permtree.Voice, "builtin/time_now", "", c, c == permtree.Off); err != nil {
			t.Fatal(err)
		}
	}
	rules, err := readRules(filepath.Join(dir, permissionsFile))
	if err != nil || len(rules) != 1 || rules[0].Cell != permtree.Off || !rules[0].Locked || rules[0].Source != permtree.SourceOwner {
		t.Fatalf("rules = %+v, %v", rules, err)
	}
}

func TestPermEdit_Refusals(t *testing.T) {
	dir := editDir(t)
	for _, tt := range []struct {
		name    string
		h       permtree.Holder
		node    string
		target  string
		cell    permtree.Cell
		lock    bool
		message string
	}{
		{"a lock that allows", permtree.Chat, "builtin/http_read", "", permtree.Allow, true, "a lock holds Off or Ask"},
		{"a chat's own column", permtree.InChat("c1"), "builtin/file_read", "", permtree.Off, false, "its answers set"},
		{"an unknown source", permtree.Chat, "nowhere/x", "", permtree.Ask, false, "unknown source"},
		{"no such built-in tool", permtree.Chat, "builtin/teleport", "", permtree.Ask, false, "no built-in tool"},
		{"a target under a tool without targets", permtree.Chat, "builtin/file_read", "notes/*", permtree.Ask, false, "has no targets"},
		{"a target on a secret", permtree.Chat, "secret/token", "x", permtree.Ask, false, "secret"},
		{"an extension that is not there", permtree.Chat, "mcp/ghost/tool", "", permtree.Ask, false, `no extension "ghost"`},
		{"an unusable holder", permtree.Holder("agent:"), "builtin/file_read", "", permtree.Ask, false, "no usable name"},
		{"a cell that is not one", permtree.Chat, "builtin/file_read", "", permtree.Unset, false, "not a rule"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := SetRuleIn(dir, tt.h, tt.node, tt.target, tt.cell, tt.lock)
			if err == nil || !strings.Contains(err.Error(), tt.message) {
				t.Fatalf("err = %v, want it to say %q", err, tt.message)
			}
		})
	}
	if rules, _ := readRules(filepath.Join(dir, permissionsFile)); len(rules) != 0 {
		t.Errorf("a refused edit wrote %+v", rules)
	}
}

// A workspace that was never opened with the tree is not written over: its first open migrates, and
// a permissions.json made here first would stop that.
func TestPermEdit_NeedsAnOpenedWorkspace(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := SetRuleIn(dir, permtree.Chat, "builtin/file_read", "", permtree.Ask, false); err == nil || !strings.Contains(err.Error(), "open the workspace once") {
		t.Errorf("set: %v", err)
	}
	if _, err := RemoteAllowIn(dir, "d1", []string{"file_read"}); err == nil {
		t.Error("remote allow wrote into a workspace never opened")
	}
	if _, err := os.Stat(filepath.Join(dir, permissionsFile)); err == nil {
		t.Error("a permissions.json appeared")
	}
}

// A file that cannot be read is not written over, whoever asks.
func TestPermEdit_BrokenFileIsKept(t *testing.T) {
	dir := editDir(t)
	file := filepath.Join(dir, permissionsFile)
	if err := os.WriteFile(file, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := SetRuleIn(dir, permtree.Chat, "builtin/file_read", "", permtree.Ask, false); err == nil {
		t.Error("set over a broken file")
	}
	if got, _ := os.ReadFile(file); string(got) != "not json" {
		t.Errorf("file = %q", got)
	}
}

// Allow on a tool with targets covers none: the owner is told, and "*" is the word for every one.
func TestPermEdit_AllowWithoutTargetWarns(t *testing.T) {
	dir := editDir(t)
	_, warn, err := SetRuleIn(dir, permtree.Chat, "builtin/http_read", "", permtree.Allow, false)
	if err != nil || !strings.Contains(warn, `"*"`) {
		t.Errorf("warn = %q, err = %v", warn, err)
	}
	if _, warn, err = SetRuleIn(dir, permtree.Chat, "builtin/http_read", "*", permtree.Allow, false); err != nil || warn != "" {
		t.Errorf("on * : warn = %q, err = %v", warn, err)
	}
}

// remote allow gives a device each tool the cell its Kind gives an unwatched caller, replaces what it
// had, leaves the other devices alone, and takes an MCP tool by its node.
func TestPermEdit_RemoteAllow(t *testing.T) {
	dir := editDir(t)
	if _, _, err := SetRuleIn(dir, permtree.Remote("other"), "builtin/file_read", "", permtree.Allow, false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := SetRuleIn(dir, permtree.Remote("d1"), "builtin/file_read", "", permtree.Off, false); err != nil {
		t.Fatal(err)
	}
	rules, err := RemoteAllowIn(dir, "d1", []string{"file_read", "http_read", "file_write", "mcp/portainer/deploy"})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, r := range rules {
		got[r.Node+"|"+r.Target] = r.Cell.String()
		if r.Holder != permtree.Remote("d1") || r.Source != permtree.SourceOwner {
			t.Errorf("rule %+v", r)
		}
	}
	want := map[string]string{
		"builtin/file_read|":    "allow",
		"builtin/http_read|":    "ask",
		"builtin/file_write|":   "ask",
		"mcp/portainer/deploy|": "ask",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
	p := testPerms(t, dir, nil)
	if got := ruling(t, p, permtree.Remote("d1"), gate.Action{Tool: "file_read", Kind: "file_read"}); got != "allow" {
		t.Errorf("d1 file_read = %s", got)
	}
	if got := ruling(t, p, permtree.Remote("other"), gate.Action{Tool: "file_read", Kind: "file_read"}); got != "allow" {
		t.Errorf("the other device lost its rule: %s", got)
	}
	if got := ruling(t, p, permtree.Remote("d2"), gate.Action{Tool: "file_read", Kind: "file_read"}); got != "deny" {
		t.Errorf("a device nothing was set for = %s", got)
	}

	for _, bad := range [][]string{{"teleport"}, {"mcp/ghost/x"}, {"mcp/portainer"}, {}} {
		if _, err := RemoteAllowIn(dir, "d1", bad); err == nil {
			t.Errorf("remote allow %v succeeded", bad)
		}
	}
}

// The view a folder alone can build has the built-in tools placed and the rules on a daemon's nodes
// kept apart.
func TestPermEdit_ViewInFolder(t *testing.T) {
	dir := editDir(t)
	if _, _, err := SetRuleIn(dir, permtree.Chat, "mcp/portainer/deploy", "", permtree.Off, false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := SetRuleIn(dir, permtree.Chat, "builtin/file_write", "notes/*", permtree.Allow, false); err != nil {
		t.Fatal(err)
	}
	v, err := PermissionViewIn(dir, []permtree.Holder{permtree.Chat}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Unplaced) != 1 || v.Unplaced[0].Node != "mcp/portainer/deploy" {
		t.Errorf("unplaced = %+v", v.Unplaced)
	}
	hs, err := StoredHolders(dir)
	if err != nil || len(hs) != 2 {
		t.Errorf("holders = %v, %v", hs, err)
	}
}
