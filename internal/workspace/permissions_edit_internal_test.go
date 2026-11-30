package workspace

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/internal/permtree"
)

// The running tree takes the owner's edits and decides by them at once, with no reload.
func TestPermissionsSetRule_DecidesAtOnce(t *testing.T) {
	dir := editDir(t)
	p := testPerms(t, dir, nil)
	a := permtree.Agent("scribe")
	if got := ruling(t, p, a, writeNotes); got != "deny" {
		t.Fatalf("an agent has %s before anything is set, want deny", got)
	}
	r, warn, err := p.SetRule(a, "builtin/file_write", "notes/*", permtree.Allow, false)
	if err != nil || warn != "" || r.Source != permtree.SourceOwner {
		t.Fatalf("set: %+v %q %v", r, warn, err)
	}
	if got := ruling(t, p, a, writeNotes); got != "allow" {
		t.Errorf("notes/a.md = %s, want allow", got)
	}
	had, err := p.ClearRule(a, "builtin/file_write", "notes/*")
	if err != nil || !had {
		t.Fatalf("clear: %v %v", had, err)
	}
	if got := ruling(t, p, a, writeNotes); got != "deny" {
		t.Errorf("after clear = %s, want deny", got)
	}
	if had, err := p.ClearRule(a, "builtin/file_write", "notes/*"); err != nil || had {
		t.Errorf("clearing nothing = %v %v, want false, nil", had, err)
	}
}

// Allow on a tool that takes targets covers none: the warning says so, and "*" is the explicit way.
func TestPermissionsSetRule_AllowOnATargetedNodeWarns(t *testing.T) {
	p := testPerms(t, editDir(t), nil)
	_, warn, err := p.SetRule(permtree.Agent("scribe"), "builtin/file_write", "", permtree.Allow, false)
	if err != nil || !strings.Contains(warn, `"*"`) {
		t.Fatalf("warn = %q, err = %v, want the warning about \"*\"", warn, err)
	}
	if _, warn, err = p.SetRule(permtree.Agent("scribe"), "builtin/file_write", "*", permtree.Allow, false); err != nil || warn != "" {
		t.Fatalf("allow on * = %q, %v, want no warning", warn, err)
	}
}

// What the tree or the owner's rules refuse is refused here, and nothing is written.
func TestPermissionsSetRule_Refusals(t *testing.T) {
	for _, tt := range []struct {
		name         string
		h            permtree.Holder
		node, target string
		cell         permtree.Cell
		lock         bool
		want         string
	}{
		{"a chat's own column", permtree.InChat("c1"), "builtin/file_write", "a", permtree.Allow, false, "its answers set"},
		{"an unknown holder", permtree.Holder("nobody"), "builtin/file_write", "", permtree.Ask, false, "unknown holder"},
		{"no such tool", permtree.Chat, "builtin/nope", "", permtree.Ask, false, "no node"},
		{"a target on a tool without targets", permtree.Chat, "builtin/time_now", "x", permtree.Ask, false, "no targets"},
		{"a target on a group", permtree.Chat, "builtin", "x", permtree.Ask, false, "group"},
		{"a lock that allows", permtree.Chat, "builtin/time_now", "", permtree.Allow, true, "lock"},
		{"no cell", permtree.Chat, "builtin/time_now", "", permtree.Unset, false, "not a rule"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := editDir(t)
			p := testPerms(t, dir, nil)
			_, _, err := p.SetRule(tt.h, tt.node, tt.target, tt.cell, tt.lock)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tt.want)
			}
			if rules, rerr := readRules(filepath.Join(dir, permissionsFile)); rerr != nil || len(rules) != 0 {
				t.Errorf("stored %v (%v), want nothing", rules, rerr)
			}
		})
	}
}

// A lock the owner sets stays with the rule and keeps an answer from allowing there.
func TestPermissionsSetRule_LockIsKept(t *testing.T) {
	p := testPerms(t, editDir(t), nil)
	if _, _, err := p.SetRule(permtree.Chat, "builtin/time_now", "", permtree.Ask, true); err != nil {
		t.Fatal(err)
	}
	st := p.cur.Load()
	if !st.tree.Locked(permtree.InChat("c1"), "builtin/time_now", "") {
		t.Error("the tree does not report the lock")
	}
	if st.tree.Locked(permtree.InChat("c1"), "builtin/file_read", "") {
		t.Error("the lock reaches a node it does not cover")
	}
}

// The terminal and the app edit under one set of rules: what one refuses the other refuses, a
// chat's own column included, for a set and for a clear alike.
func TestOwnerEdits_TheTerminalAndTheAppRefuseAlike(t *testing.T) {
	dir := editDir(t)
	p := testPerms(t, editDir(t), nil)
	for _, h := range []permtree.Holder{permtree.InChat("c1"), permtree.Holder("nobody")} {
		_, _, inFolder := SetRuleIn(dir, h, "builtin/file_read", "", permtree.Ask, false)
		_, _, running := p.SetRule(h, "builtin/file_read", "", permtree.Ask, false)
		if inFolder == nil || running == nil || inFolder.Error() != running.Error() {
			t.Errorf("set for %s: terminal %v, app %v, want the same refusal", h, inFolder, running)
		}
		_, inFolder = ClearRuleIn(dir, h, "builtin/file_read", "")
		_, running = p.ClearRule(h, "builtin/file_read", "")
		if inFolder == nil || running == nil || inFolder.Error() != running.Error() {
			t.Errorf("clear for %s: terminal %v, app %v, want the same refusal", h, inFolder, running)
		}
	}
	_, warnIn, err := SetRuleIn(dir, permtree.Chat, "builtin/http_read", "", permtree.Allow, false)
	if err != nil {
		t.Fatal(err)
	}
	_, warnRunning, err := p.SetRule(permtree.Chat, "builtin/http_read", "", permtree.Allow, false)
	if err != nil || warnIn == "" || warnIn != warnRunning {
		t.Errorf("warnings: terminal %q, app %q (%v), want the same one", warnIn, warnRunning, err)
	}
}
