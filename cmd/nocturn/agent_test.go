package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// show tells the request apart from what was given; accept gives what was asked, per tool with the
// cell its Kind gives an unwatched run, and show then says so.
func TestAgentShowAndAccept(t *testing.T) {
	dir := t.TempDir()
	adir := filepath.Join(dir, "agents", "scout")
	if err := os.MkdirAll(adir, 0o700); err != nil {
		t.Fatal(err)
	}
	md := "---\ntools:\n  - time_now\n  - http_read\n---\nScout.\n"
	if err := os.WriteFile(filepath.Join(adir, "agent.md"), []byte(md), 0o600); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if code := agentAccept(&out, dir, "main", "scout"); code == 0 {
		t.Fatal("accepted in a workspace never opened with the tree, which would skip its migration")
	}
	if err := os.WriteFile(filepath.Join(dir, "permissions.json"), []byte(`{"version":1,"rules":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := agentShow(&out, dir, "scout"); code != 0 {
		t.Fatalf("show = %d", code)
	}
	if !strings.Contains(out.String(), "2 requested tool(s) not given") {
		t.Fatalf("show before accepting:\n%s", out.String())
	}

	out.Reset()
	if code := agentAccept(&out, dir, "main", "scout"); code != 0 {
		t.Fatalf("accept = %d", code)
	}
	if !strings.Contains(out.String(), "http_read") || !strings.Contains(out.String(), "time_now") {
		t.Fatalf("accept printed:\n%s", out.String())
	}

	out.Reset()
	agentShow(&out, dir, "scout")
	got := out.String()
	for _, want := range []string{"http_read", "ask", "time_now", "allow"} {
		if !strings.Contains(got, want) {
			t.Fatalf("show after accepting lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "not given") {
		t.Fatalf("show after accepting still has a pending request:\n%s", got)
	}
	if code := agentShow(&out, dir, "nobody"); code == 0 {
		t.Fatal("show of an unknown agent succeeded")
	}
}
