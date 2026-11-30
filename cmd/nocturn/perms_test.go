package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/internal/auth"
	"github.com/efuturetoday/nocturn/internal/permtree"
)

func permsEnv(t *testing.T, devs ...auth.Device) *holderEnv {
	t.Helper()
	dir := t.TempDir()
	must(t, os.WriteFile(filepath.Join(dir, "permissions.json"), []byte(`{"version":1,"rules":[]}`), 0o600))
	must(t, os.MkdirAll(filepath.Join(dir, "agents", "scribe"), 0o700))
	must(t, os.WriteFile(filepath.Join(dir, "agents", "scribe", "agent.md"),
		[]byte("---\nname: scribe\ndescription: writes\ntools: [file_read]\n---\nYou write.\n"), 0o600))
	return &holderEnv{dir: dir, devices: func() ([]auth.Device, error) { return devs, nil }}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestParseHolder(t *testing.T) {
	env := permsEnv(t,
		auth.Device{ID: "d1", Name: "claude"},
		auth.Device{ID: "d2", Name: "twin"}, auth.Device{ID: "d3", Name: "twin"},
	)
	ok := map[string]permtree.Holder{
		"chat": permtree.Chat, "voice": permtree.Voice, "agent:scribe": permtree.Agent("scribe"),
		"remote:d1": permtree.Remote("d1"), "remote:claude": permtree.Remote("d1"), // a name resolves to the id
		"remote:d3": permtree.Remote("d3"), "ext:gmail": permtree.Extension("gmail"),
	}
	for in, want := range ok {
		if got, err := parseHolder(env, in); err != nil || got != want {
			t.Errorf("%s = %q, %v; want %q", in, got, err, want)
		}
	}
	bad := map[string]string{
		"chat:c1":       "set chat for every chat",
		"agent:nobody":  "no agent",
		"agent:":        "not a holder",
		"remote:ghost":  "no paired device",
		"remote:twin":   "2 devices are called",
		"phone":         "not a holder",
		"":              "not a holder",
		"remote:":       "not a holder",
		"Chat":          "not a holder",
		"ext:":          "not a holder",
		"agent:scribe ": "no agent",
	}
	for in, msg := range bad {
		if _, err := parseHolder(env, in); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%q: err = %v, want %q", in, err, msg)
		}
	}
	broken := &holderEnv{dir: env.dir, devices: func() ([]auth.Device, error) { return nil, errors.New("unreadable") }}
	if _, err := parseHolder(broken, "remote:d1"); err == nil || !strings.Contains(err.Error(), "unreadable") {
		t.Errorf("a registry that cannot be read: %v", err)
	}
	if _, err := parseHolder(broken, "chat"); err != nil {
		t.Errorf("chat needs no registry: %v", err)
	}
}

func TestParseNode(t *testing.T) {
	for in, want := range map[string]string{"file_write": "builtin/file_write", "builtin/file_write": "builtin/file_write", "mcp/s/t": "mcp/s/t", "builtin": "builtin"} {
		if got := parseNode(in); got != want {
			t.Errorf("parseNode(%q) = %q, want %q", in, got, want)
		}
	}
}

func run(t *testing.T, f func(out *bytes.Buffer) int) (int, string) {
	t.Helper()
	var out bytes.Buffer
	code := f(&out)
	return code, out.String()
}

// set, show and clear on one folder: what is set shows where it comes from, and clearing returns it
// to its default.
func TestPermsSetShowClear(t *testing.T) {
	env := permsEnv(t, auth.Device{ID: "d1", Name: "claude"})
	code, out := run(t, func(o *bytes.Buffer) int {
		return permsSet(o, env, "main", []string{"agent:scribe", "file_write", "notes/*", "allow"}, false, false, "")
	})
	if code != 0 || !strings.Contains(out, "agent:scribe: builtin/file_write [notes/*] -> allow") || !strings.Contains(out, "nocturn reload -w main") {
		t.Fatalf("set = %d\n%s", code, out)
	}
	_, out = run(t, func(o *bytes.Buffer) int { return permsShow(o, env, "agent:scribe", "", false) })
	if !strings.Contains(out, "builtin/file_write [notes/*]") || !strings.Contains(out, "allow  set by owner") {
		t.Errorf("show:\n%s", out)
	}
	_, out = run(t, func(o *bytes.Buffer) int { return permsShow(o, env, "chat", "file_write", false) })
	for _, want := range []string{"builtin/file_write [notes/*]", "agent:scribe", "remote:d1 (claude)", "default"} {
		if !strings.Contains(out, want) {
			t.Errorf("show --node lacks %q:\n%s", want, out)
		}
	}
	if code, out = run(t, func(o *bytes.Buffer) int {
		return permsClear(o, env, "main", []string{"agent:scribe", "file_write", "notes/*"}, false, "")
	}); code != 0 || !strings.Contains(out, "cleared") {
		t.Fatalf("clear = %d\n%s", code, out)
	}
	_, out = run(t, func(o *bytes.Buffer) int { return permsShow(o, env, "agent:scribe", "", false) })
	if !strings.Contains(out, "nothing") {
		t.Errorf("after clear:\n%s", out)
	}
	if _, out = run(t, func(o *bytes.Buffer) int {
		return permsClear(o, env, "main", []string{"agent:scribe", "file_write", "notes/*"}, false, "")
	}); !strings.Contains(out, "nothing to clear") {
		t.Errorf("clearing twice:\n%s", out)
	}
}

func TestPermsRefusals(t *testing.T) {
	env := permsEnv(t)
	for _, args := range [][]string{
		{"chat", "http_read", "allow"}, // fine: a warning, not a refusal; checked below
		{"chat:c1", "file_read", "off"},
		{"chat", "file_read", "maybe"},
		{"chat", "teleport", "ask"},
		{"chat", "file_read"},
		{"agent:nobody", "file_read", "ask"},
	} {
		code, _ := run(t, func(o *bytes.Buffer) int { return permsSet(o, env, "main", args, false, false, "") })
		wantFail := args[0] != "chat" || args[1] != "http_read"
		if (code != 0) != wantFail {
			t.Errorf("set %v = %d", args, code)
		}
	}
	if code, _ := run(t, func(o *bytes.Buffer) int {
		return permsSet(o, env, "main", []string{"chat", "http_read", "allow"}, true, false, "")
	}); code == 0 {
		t.Error("a lock on allow was accepted")
	}
}

func TestRemoteAllowAndShow(t *testing.T) {
	env := permsEnv(t, auth.Device{ID: "d1", Name: "claude", Class: auth.ClassAgent})
	code, out := run(t, func(o *bytes.Buffer) int {
		return remoteAllow(o, env, "main", "claude", []string{"file_read", "http_read"}, false, "")
	})
	if code != 0 || !strings.Contains(out, "file_read") || !strings.Contains(out, "ask") {
		t.Fatalf("allow = %d\n%s", code, out)
	}
	_, out = run(t, func(o *bytes.Buffer) int { return remoteShow(o, env, "d1") })
	if !strings.Contains(out, "builtin/file_read") || !strings.Contains(out, "set by owner") {
		t.Errorf("show:\n%s", out)
	}
	if code, _ = run(t, func(o *bytes.Buffer) int {
		return remoteAllow(o, env, "main", "nobody", []string{"file_read"}, false, "")
	}); code == 0 {
		t.Error("allowed for a device that is not paired")
	}
	if code, _ = run(t, func(o *bytes.Buffer) int { return remoteAllow(o, env, "main", "d1", []string{"teleport"}, false, "") }); code == 0 {
		t.Error("allowed a tool that does not exist")
	}
}
