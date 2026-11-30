package workspace

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/secret/bitwarden"
	"github.com/efuturetoday/nocturn/internal/secret/provider"
)

// syncBuffer is a log sink a test reads while the workspace writes to it.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// testCreds are the credentials the tests add a source with; none of them may show anywhere.
var testCreds = SourceCredentials{
	"client_id": "user.6f1c2b9e-client-id", "client_secret": "Cl1entSecretValue", "email": "Nocturn@Home.Example",
	"master_password": "correct horse battery staple",
}

// sourceBitwarden is the provider the tests' sources are of.
const sourceBitwarden = "bitwarden"

// bitwardenFields are the credentials a Bitwarden source keeps in the vault.
var bitwardenFields = []string{"client_id", "client_secret", "email", "master_password"}

func (c SourceCredentials) values() []string {
	return []string{c["client_id"], c["client_secret"], c["email"], strings.ToLower(c["email"]), c["master_password"]}
}

// standIn opens every source with fn, handed what a Bitwarden client would be configured with, for
// the length of the test.
func standIn(t *testing.T, fn func(ctx context.Context, name string, cfg bitwarden.Config, log *slog.Logger) (mirrored, error)) {
	t.Helper()
	old := openSource
	openSource = func(ctx context.Context, _ provider.Provider, o provider.Opening) (mirrored, error) {
		return fn(ctx, o.Name, bitwarden.Config{
			URL: o.Settings["url"], Collection: o.Settings["collection"], Organization: o.Settings["organization"],
			ClientID: o.Credentials["client_id"], ClientSecret: o.Credentials["client_secret"],
			Email: o.Credentials["email"], MasterPassword: o.Credentials["master_password"],
		}, o.Log)
	}
	t.Cleanup(func() { openSource = old })
}

// daemonWorkspace opens a workspace with a vault and no source, as a daemon runs it, logging into the
// returned buffer at Debug, and opens Bitwarden sources with open.
func daemonWorkspace(t *testing.T, open func(bitwarden.Config) (mirrored, error)) (*Workspace, string, *syncBuffer) {
	t.Helper()
	standIn(t, func(_ context.Context, _ string, cfg bitwarden.Config, _ *slog.Logger) (mirrored, error) {
		return open(cfg)
	})
	dir := t.TempDir()
	master, err := secret.DeriveMaster("secret-sources", []byte("0123456789abcdef"), secret.WithWorkFactor(10))
	if err != nil {
		t.Fatal(err)
	}
	logs := &syncBuffer{}
	log := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	w, err := Open(Host{LLM: noLLM{}, Master: master, Log: log}, "test", dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.Close)
	return w, dir, logs
}

func bitwardenSource() SecretSource {
	return SecretSource{Name: sourceBitwarden, Type: sourceBitwarden, Settings: map[string]string{"url": "https://vault.home.example", "collection": "nocturn"}, Sync: "10m"}
}

// A source added while the daemon runs is locked until it is synced, then connected with its items
// as nodes; adding it again with other credentials opens it afresh with those.
func TestSecretSources_AddThenSync(t *testing.T) {
	coll := &fakeCollection{material: map[string]secret.Material{}}
	coll.set(secret.Item{Ref: secret.Ref{Source: "bitwarden", Item: "id-1"}, Name: "Grafana", Type: secret.ItemNote,
		Destinations: []secret.Destination{{Scheme: "https", Host: "grafana.home.example"}}})
	var opened []bitwarden.Config
	w, _, _ := daemonWorkspace(t, func(cfg bitwarden.Config) (mirrored, error) {
		opened = append(opened, cfg)
		return coll, nil
	})

	if err := w.AddSecretSource(bitwardenSource(), testCreds, AddSource); err != nil {
		t.Fatal(err)
	}
	list, err := w.SecretSources()
	if err != nil || len(list) != 1 || list[0].State != SourceLocked || len(list[0].Stored) != 4 {
		t.Fatalf("before the sync: %+v, %v", list, err)
	}
	if err := w.SyncSecretSource(t.Context(), sourceBitwarden); err != nil {
		t.Fatal(err)
	}
	list, _ = w.SecretSources()
	if s := list[0]; s.State != SourceConnected || s.Reason != "" || s.Items != 1 || s.Synced.IsZero() || s.Syncing {
		t.Fatalf("after the sync: %+v", s)
	}
	if _, ok := w.perms.cur.Load().tree.Node("secret/grafana"); !ok {
		t.Fatal("the item is not a node")
	}

	other := maps.Clone(testCreds)
	other["master_password"] = "another password"
	if err := w.AddSecretSource(bitwardenSource(), other, AddSource); err == nil || !strings.Contains(err.Error(), "configured already") {
		t.Fatalf("an add under a taken name: %v", err)
	}
	if err := w.AddSecretSource(bitwardenSource(), other, ReplaceSource); err != nil {
		t.Fatal(err)
	}
	if err := w.SyncSecretSource(t.Context(), sourceBitwarden); err != nil {
		t.Fatal(err)
	}
	if len(opened) != 2 || opened[1].MasterPassword != "another password" {
		t.Fatalf("opened %d times, last with the new password: %v", len(opened), len(opened) == 2 && opened[1].MasterPassword == "another password")
	}
	if err := w.SyncSecretSource(t.Context(), "nope"); err == nil {
		t.Fatal("synced a source that is not configured")
	}
}

// What the server and the client say about a failure names the credentials it was given; none of
// that reaches the reason a surface shows, a skipped item's reason or the log.
func TestSecretSources_FailuresNeverCarryTheCredentials(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want SourceState
	}{
		{"rejected", fmt.Errorf("login with the API key: %w: server: client %s with secret %s is unknown", bitwarden.ErrRejected, testCreds["client_id"], testCreds["client_secret"]), SourceRejected},
		{"locked", fmt.Errorf("the master password of %s (%s) opens nothing: %w", strings.ToLower(testCreds["email"]), testCreds["master_password"], bitwarden.ErrLocked), SourceLocked},
		{"error", fmt.Errorf("POST /identity?client_id=%s&username=%s: connection refused", "user.6f1c2b9e-client-id", "Nocturn%40Home.Example"), SourceFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, dir, logs := daemonWorkspace(t, func(bitwarden.Config) (mirrored, error) { return nil, tc.err })
			if err := w.AddSecretSource(bitwardenSource(), testCreds, AddSource); err != nil {
				t.Fatal(err)
			}
			if err := w.SyncSecretSource(t.Context(), sourceBitwarden); err != nil {
				t.Fatal(err)
			}
			list, _ := w.SecretSources()
			if len(list) != 1 || list[0].State != tc.want || !strings.Contains(list[0].Reason, "[redacted]") {
				t.Fatalf("sources %+v", list)
			}
			seen := fmt.Sprintf("%+v", list) + logs.String() + readAll(t, dir)
			for _, v := range testCreds.values() {
				if strings.Contains(seen, v) {
					t.Errorf("%q shows: %s", v, seen)
				}
			}
		})
	}
}

// readAll is every file of the workspace that is not the encrypted vault, as text.
func readAll(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	for _, name := range []string{secretsFile, aliasesFile, permissionsFile} {
		data, _ := os.ReadFile(filepath.Join(dir, name)) // a file not written is nothing to find
		b.Write(data)
	}
	return b.String()
}

// Removing a source while the daemon runs takes its keys, its nodes and every rule on them at once.
func TestSecretSources_RemoveDropsNodesAndRules(t *testing.T) {
	coll := &fakeCollection{material: map[string]secret.Material{}}
	coll.set(secret.Item{Ref: secret.Ref{Source: "bitwarden", Item: "id-1"}, Name: "Grafana", Type: secret.ItemNote,
		Destinations: []secret.Destination{{Scheme: "https", Host: "grafana.home.example"}}})
	w, dir, _ := daemonWorkspace(t, func(bitwarden.Config) (mirrored, error) { return coll, nil })
	if err := w.AddSecretSource(bitwardenSource(), testCreds, AddSource); err != nil {
		t.Fatal(err)
	}
	if err := w.SyncSecretSource(t.Context(), sourceBitwarden); err != nil {
		t.Fatal(err)
	}
	if err := w.perms.set(permtree.Rule{Node: "secret/grafana", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.SourceOwner}); err != nil {
		t.Fatal(err)
	}

	if err := w.RemoveSecretSource(sourceBitwarden); err != nil {
		t.Fatal(err)
	}
	if list, _ := w.SecretSources(); len(list) != 0 {
		t.Fatalf("still listed: %+v", list)
	}
	if _, ok := w.perms.cur.Load().tree.Node("secret/grafana"); ok {
		t.Fatal("the item is still a node")
	}
	rules, _ := readRules(filepath.Join(dir, permissionsFile))
	if slices.ContainsFunc(rules, func(r permtree.Rule) bool { return r.Node == "secret/grafana" }) {
		t.Fatal("the rule on the item stayed")
	}
	aliases, _ := readSecretAliases(dir)
	if _, ok := aliases.Aliases[sourceBitwarden]; ok {
		t.Fatal("the aliases stayed")
	}
	coll.mu.Lock()
	locked := coll.locked
	coll.mu.Unlock()
	if !locked {
		t.Fatal("the client was not locked")
	}
	for _, field := range bitwardenFields {
		if _, ok := w.sec.vault.Get(sourceKey(sourceBitwarden, field)); ok {
			t.Fatalf("the %s stayed in the vault", field)
		}
	}
}

// A source is refused before anything is stored when its URL would carry the credentials in clear.
func TestSecretSources_AddRefusesAPlainURL(t *testing.T) {
	w, dir, _ := daemonWorkspace(t, func(bitwarden.Config) (mirrored, error) { return nil, bitwarden.ErrLocked })
	src := bitwardenSource()
	src.Settings["url"] = "http://vault.home.example"
	err := w.AddSecretSource(src, testCreds, AddSource)
	if err == nil || !strings.Contains(err.Error(), "loopback") {
		t.Fatalf("err = %v", err)
	}
	if _, ok := w.sec.vault.Get(sourceKey(sourceBitwarden, "master_password")); ok {
		t.Fatal("the master password was stored")
	}
	if cfg, _ := readSecretsConfig(dir); len(cfg.Sources) != 0 {
		t.Fatalf("configured: %+v", cfg.Sources)
	}
}

func TestRedactValue(t *testing.T) {
	for _, tc := range []struct{ text, value, want string }{
		{"key of Nocturn@Home.Example refused", "nocturn@home.example", "key of [redacted] refused"},
		{"username=a%40b.example&x", "a@b.example", "username=[redacted]&x"},
		{"pw a b c twice: a b c", "a b c", "pw [redacted] twice: [redacted]"},
		{"nothing here", "", "nothing here"},
	} {
		if got := redactValue(tc.text, tc.value); got != tc.want {
			t.Errorf("redactValue(%q, %q) = %q, want %q", tc.text, tc.value, got, tc.want)
		}
	}
}
