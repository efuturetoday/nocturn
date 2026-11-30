package agent_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/agent"
)

// writeAgent creates dir/<name>/agent.md with the given content.
func writeAgent(t *testing.T, dir, name, content string) {
	t.Helper()
	sub := filepath.Join(dir, name)
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", sub, err)
	}
	if err := os.WriteFile(filepath.Join(sub, "agent.md"), []byte(content), 0o644); err != nil {
		t.Fatalf("write agent.md: %v", err)
	}
}

func TestDiscover_ReadsAgentMd_PerSubdir(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeAgent(t, dir, "researcher", "---\nname: researcher\ntools:\n  - http\n  - file_read\nwhen: \"*/5 * * * *\"\nmodel: deep\neffort: high\n---\nYou are a researcher.\nDig deep.\n")
	writeAgent(t, dir, "greeter", "---\nname: greeter\n---\nSay hello.\n")

	var diag agentkit.Diagnostics
	set := agent.Discover(dir, &diag)
	if len(set) != 2 {
		t.Fatalf("Discover found %d agents, want 2: %v", len(set), set)
	}

	r, ok := set.Get("researcher")
	if !ok {
		t.Fatal("researcher not discovered")
	}
	if r.When != "*/5 * * * *" {
		t.Errorf("researcher When = %q, want %q", r.When, "*/5 * * * *")
	}
	if r.Effort != agentkit.Effort("high") {
		t.Errorf("researcher Effort = %q, want high", r.Effort)
	}
	if r.Model != "deep" {
		t.Errorf("researcher Model = %q, want deep", r.Model)
	}
	if want := "You are a researcher.\nDig deep."; r.Instructions != want {
		t.Errorf("researcher Instructions = %q, want %q", r.Instructions, want)
	}
	if len(r.Tools) != 2 || r.Tools[0] != "http" || r.Tools[1] != "file_read" {
		t.Errorf("researcher Tools = %v, want [http file_read]", r.Tools)
	}

	g, ok := set.Get("greeter")
	if !ok {
		t.Fatal("greeter not discovered")
	}
	if g.When != "" {
		t.Errorf("greeter When = %q, want empty (manual only)", g.When)
	}
}

// The name is the folder; a frontmatter name is advisory only (the folder wins,
// with a mismatch warning) — identity is placement, not what the file claims.
func TestDiscover_NameIsFolder(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeAgent(t, dir, "nameless", "---\ntools: [file_read]\n---\nbody\n")           // → folder name
	writeAgent(t, dir, "folder", "---\nname: canonical\ntools: [file_read]\n---\nx") // folder wins, mismatch warns

	var diag agentkit.Diagnostics
	set := agent.Discover(dir, &diag)
	if _, ok := set.Get("nameless"); !ok {
		t.Errorf("a nameless agent.md must take its folder name")
	}
	if _, ok := set.Get("folder"); !ok {
		t.Errorf("the folder must win over the frontmatter name")
	}
	if _, ok := set.Get("canonical"); ok {
		t.Errorf("the frontmatter name must NOT become the identity")
	}
	if diag.Len() != 1 {
		t.Errorf("the name/folder mismatch must warn once, got %v", diag.All())
	}
}

func TestDiscover_MissingDir_EmptySet(t *testing.T) {
	t.Parallel()

	var diag agentkit.Diagnostics
	set := agent.Discover(filepath.Join(t.TempDir(), "does-not-exist"), &diag)
	if len(set) != 0 || diag.Len() != 0 {
		t.Errorf("Discover on missing dir = %v (%d diags), want empty set", set, diag.Len())
	}
}

func TestDiscover_NonDirEntries_Skipped(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeAgent(t, dir, "real", "---\nname: real\n---\nbody\n")
	// A loose file at the root is not a subdir → skipped.
	if err := os.WriteFile(filepath.Join(dir, "loose.md"), []byte("not an agent"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A subdir without an agent.md yields (nil, nil) from loadAgent → skipped.
	if err := os.MkdirAll(filepath.Join(dir, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}

	var diag agentkit.Diagnostics
	set := agent.Discover(dir, &diag)
	if len(set) != 1 {
		t.Fatalf("Discover = %d agents, want 1 (only 'real'): %v", len(set), set)
	}
	if _, ok := set.Get("real"); !ok {
		t.Error("expected 'real' agent")
	}
}

// The fields parse: description and a wall-clock budget. An autonomy: line is no longer read: the
// agent loads, and a diagnostic says where its meaning went.
func TestDiscover_ParsesDescriptionBudget_ReportsAutonomy(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeAgent(t, dir, "watcher", "---\nname: watcher\ndescription: keeps an eye out\nbudget: 90s\nautonomy: guarded\n---\nWatch.\n")
	writeAgent(t, dir, "plain", "---\nname: plain\n---\nbody\n")

	var diag agentkit.Diagnostics
	set := agent.Discover(dir, &diag)
	a, ok := set.Get("watcher")
	if !ok {
		t.Fatal("watcher not discovered")
	}
	if a.Description != "keeps an eye out" || a.Budget != 90*time.Second {
		t.Errorf("watcher = %+v", a)
	}
	if diag.Len() != 1 || !strings.Contains(diag.All()[0].Message, "autonomy: is no longer read") {
		t.Fatalf("diagnostics = %v, want one about autonomy:", diag.All())
	}
}

// A bad budget is fail-closed: the agent is skipped with a diagnostic rather than run with the wrong
// bound.
func TestDiscover_BadBudget_Skipped(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeAgent(t, dir, "badbudget", "---\nname: badbudget\nbudget: soon\n---\nbody\n")
	writeAgent(t, dir, "good", "---\nname: good\n---\nbody\n")

	var diag agentkit.Diagnostics
	set := agent.Discover(dir, &diag)
	if _, ok := set.Get("good"); !ok || len(set) != 1 {
		t.Fatalf("only the good agent must load, got %v", set)
	}
	if diag.Len() != 1 {
		t.Errorf("want 1 diagnostic, got %d: %v", diag.Len(), diag.All())
	}
}

// A malformed agent.md is skipped with a diagnostic — never aborts the scan, never half-loads.
func TestDiscover_MalformedSkipped(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeAgent(t, dir, "broken", "---\ntools: [unclosed\n---\nbad yaml\n")
	writeAgent(t, dir, "good", "---\nname: good\n---\nbody\n")

	var diag agentkit.Diagnostics
	set := agent.Discover(dir, &diag)
	if _, ok := set.Get("good"); !ok || len(set) != 1 {
		t.Fatalf("a malformed agent must not stop the good one: %v", set)
	}
	if diag.Len() != 1 {
		t.Fatalf("want 1 diagnostic for the malformed agent, got %d: %v", diag.Len(), diag.All())
	}
}

// A misspelled effort skips the agent rather than run it with a value every provider rejects.
func TestDiscover_BadEffort_Skipped(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeAgent(t, dir, "eager", "---\neffort: maximum\n---\nbody\n")

	var diag agentkit.Diagnostics
	if set := agent.Discover(dir, &diag); len(set) != 0 {
		t.Fatalf("Discover kept %v, want the agent skipped", set)
	}
	if diag.Len() != 1 {
		t.Fatalf("want 1 diagnostic for the bad effort, got %v", diag.All())
	}
}

// An agent's asks park by default when it runs on a schedule and wait when it runs by hand; park:
// says otherwise either way.
func TestDiscover_Park(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeAgent(t, dir, "cron", "---\nwhen: \"0 6 * * *\"\n---\nx\n")
	writeAgent(t, dir, "manual", "---\n---\nx\n")
	writeAgent(t, dir, "cronwaits", "---\nwhen: \"0 6 * * *\"\npark: false\n---\nx\n")
	writeAgent(t, dir, "manualparks", "---\npark: true\n---\nx\n")

	var diag agentkit.Diagnostics
	set := agent.Discover(dir, &diag)
	for name, want := range map[string]bool{"cron": true, "manual": false, "cronwaits": false, "manualparks": true} {
		a, ok := set.Get(name)
		if !ok {
			t.Fatalf("no agent %s", name)
		}
		if a.Parks() != want {
			t.Errorf("%s parks = %v, want %v", name, a.Parks(), want)
		}
	}
}
