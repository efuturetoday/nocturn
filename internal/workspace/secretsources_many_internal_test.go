package workspace

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/secret/bitwarden"
)

// manySources opens a workspace in dir as a daemon runs it, logging into logs, whose Bitwarden sources
// are the fake collections of colls by source name. A source colls does not name cannot be opened.
func manySources(t *testing.T, dir string, colls map[string]*fakeCollection, logs *syncBuffer) *Workspace {
	t.Helper()
	standIn(t, func(_ context.Context, name string, _ bitwarden.Config, _ *slog.Logger) (mirrored, error) {
		c, ok := colls[name]
		if !ok {
			return nil, fmt.Errorf("no server for %s: %w", name, bitwarden.ErrRejected)
		}
		c.mu.Lock()
		c.locked = false
		c.mu.Unlock()
		return c, nil
	})
	master, err := secret.DeriveMaster("secret-sources", []byte("0123456789abcdef"), secret.WithWorkFactor(10))
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	w, err := Open(Host{LLM: noLLM{}, Master: master, Log: log}, "test", dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.Close)
	return w
}

// item is a login of source with a URI at host.
func item(source, id, name, host string) secret.Item {
	return secret.Item{
		Ref: secret.Ref{Source: source, Item: id}, Name: name, Type: secret.ItemLogin,
		Destinations: []secret.Destination{{Scheme: "https", Host: host}},
	}
}

func namedSource(name, host string) SecretSource {
	return SecretSource{Name: name, Type: sourceBitwarden, Settings: map[string]string{"url": "https://" + host, "collection": "nocturn"}}
}

// officeCreds are the second source's credentials, as distinct from testCreds as they are from
// everything else.
var officeCreds = SourceCredentials{
	"client_id": "user.0ff1ce-client-id", "client_secret": "0fficeSecretValue", "email": "Ops@Office.Example",
	"master_password": "office master password",
}

func allow(t *testing.T, w *Workspace, node string) {
	t.Helper()
	if err := w.perms.set(permtree.Rule{Node: node, Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.SourceOwner}); err != nil {
		t.Fatal(err)
	}
}

func rulesOn(t *testing.T, dir, node string) int {
	t.Helper()
	rules, err := readRules(filepath.Join(dir, permissionsFile))
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, r := range rules {
		if r.Node == node {
			n++
		}
	}
	return n
}

// Two sources whose collections both hold a "Router" give the two items two aliases: the first keeps
// the name, the second has its source's after it. Each node comes from its own source and goes only
// to its own host; an Allow on one says nothing about the other; secret_list tells them apart by
// source; and the aliases hold across syncs and a restart.
func TestSecretSources_TwoSourcesOneItemNameTwoAliases(t *testing.T) {
	dir := t.TempDir()
	home := &fakeCollection{name: "home", material: map[string]secret.Material{}}
	home.set(item("home", "h-1", "Router", "router.home.example"))
	office := &fakeCollection{name: "office", material: map[string]secret.Material{}}
	office.set(item("office", "o-1", "Router", "router.office.example"))
	logs := &syncBuffer{}
	w := manySources(t, dir, map[string]*fakeCollection{"home": home, "office": office}, logs)

	if err := w.AddSecretSource(namedSource("office", "vault.office.example"), officeCreds, AddSource); err != nil {
		t.Fatal(err)
	}
	if err := w.SyncSecretSource(t.Context(), "office"); err != nil {
		t.Fatal(err)
	}
	if err := w.AddSecretSource(namedSource("home", "vault.home.example"), testCreds, AddSource); err != nil {
		t.Fatal(err)
	}
	if err := w.SyncSecretSource(t.Context(), "home"); err != nil {
		t.Fatal(err)
	}

	tree := w.perms.cur.Load().tree
	first, ok := tree.Node("secret/router")
	if !ok || first.From != "office:o-1" || !slices.Equal(first.Destinations, []string{"router.office.example"}) {
		t.Fatalf("secret/router = %+v, %v (the source synced first keeps the bare name)", first, ok)
	}
	second, ok := tree.Node("secret/router-home")
	if !ok || second.From != "home:h-1" || !slices.Equal(second.Destinations, []string{"router.home.example"}) {
		t.Fatalf("secret/router-home = %+v, %v", second, ok)
	}

	allow(t, w, "secret/router")
	tree = w.perms.cur.Load().tree
	if c := tree.Decide(permtree.Chat, "secret/router", []string{"router.office.example"}, t0()); c != permtree.Allow {
		t.Fatalf("the allowed item: %s", c)
	}
	if c := tree.Decide(permtree.Chat, "secret/router-home", []string{"router.home.example"}, t0()); c != permtree.Ask {
		t.Fatalf("the other source's item of the same name took the rule: %s, want ask", c)
	}
	if c := tree.Decide(permtree.Chat, "secret/router", []string{"router.home.example"}, t0()); c != permtree.Off {
		t.Fatalf("the allowed item may go to the other item's host: %s", c)
	}

	out, err := callAs(w, permtree.Chat, nil, toolSecretList, `{}`)
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct{ Alias, Source string }
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatal(err)
	}
	want := []struct{ Alias, Source string }{{"router", "office"}, {"router-home", "home"}}
	if !slices.Equal(rows, want) {
		t.Fatalf("secret_list = %s", out)
	}

	// Synced again, in another order, and after a restart: the names stay with their items.
	home.set(item("home", "h-1", "Router", "router.home.example"))
	office.set(item("office", "o-1", "Router", "router.office.example"))
	w.SyncSecrets(t.Context())
	w.Close()
	w = manySources(t, dir, map[string]*fakeCollection{"home": home, "office": office}, logs)
	w.SyncSecrets(t.Context())
	tree = w.perms.cur.Load().tree
	if n, ok := tree.Node("secret/router"); !ok || n.From != "office:o-1" {
		t.Fatalf("after a restart secret/router = %+v, %v", n, ok)
	}
	if n, ok := tree.Node("secret/router-home"); !ok || n.From != "home:h-1" {
		t.Fatalf("after a restart secret/router-home = %+v, %v", n, ok)
	}
	if c := tree.Decide(permtree.Chat, "secret/router-home", []string{"router.home.example"}, t0()); c != permtree.Ask {
		t.Fatalf("after a restart the rule moved: %s", c)
	}

	seen := logs.String() + readAll(t, dir)
	list, _ := w.SecretSources()
	seen += fmt.Sprintf("%+v", list)
	for _, v := range append(testCreds.values(), officeCreds.values()...) {
		if strings.Contains(seen, v) {
			t.Errorf("%q shows in the log, the files or the listing", v)
		}
	}
}

// When the item that held a name leaves its collection, its rules go with it before the name is free:
// the other source's item keeps its own alias, and an item that later gets the freed name gets no rule.
func TestSecretSources_AFreedAliasCarriesNoRule(t *testing.T) {
	dir := t.TempDir()
	home := &fakeCollection{name: "home", material: map[string]secret.Material{}}
	home.set(item("home", "h-1", "NAS", "nas.home.example"))
	office := &fakeCollection{name: "office", material: map[string]secret.Material{}}
	office.set(item("office", "o-1", "NAS", "nas.office.example"))
	w := manySources(t, dir, map[string]*fakeCollection{"home": home, "office": office}, &syncBuffer{})
	for _, src := range []SecretSource{namedSource("home", "vault.home.example"), namedSource("office", "vault.office.example")} {
		if err := w.AddSecretSource(src, testCreds, AddSource); err != nil {
			t.Fatal(err)
		}
	}
	w.SyncSecrets(t.Context())
	allow(t, w, "secret/nas")
	allow(t, w, "secret/nas-office")

	home.set() // the owner takes the NAS out of the household's collection
	w.SyncSecrets(t.Context())
	if rulesOn(t, dir, "secret/nas") != 0 {
		t.Fatal("the rule on the item taken out stayed")
	}
	tree := w.perms.cur.Load().tree
	if n, ok := tree.Node("secret/nas-office"); !ok || n.From != "office:o-1" || rulesOn(t, dir, "secret/nas-office") != 1 {
		t.Fatalf("the other source's item lost its alias or its rule: %+v, %v", n, ok)
	}

	office.set(item("office", "o-1", "NAS", "nas.office.example"), item("office", "o-2", "NAS", "nas2.office.example"))
	w.SyncSecrets(t.Context())
	tree = w.perms.cur.Load().tree
	n, ok := tree.Node("secret/nas")
	if !ok || n.From != "office:o-2" {
		t.Fatalf("the freed name went to %+v, %v", n, ok)
	}
	if c := tree.Decide(permtree.Chat, "secret/nas", []string{"nas2.office.example"}, t0()); c != permtree.Ask {
		t.Fatalf("the item given the freed name inherited a rule: %s", c)
	}
}

// While the rules of an item taken out cannot be dropped, its alias stays taken: an item synced
// meanwhile gets another name, and the stale rule can never reach it. Once the rules can be dropped,
// they are, and only then is the name free.
func TestSecretSources_AnAliasWhoseRulesStayIsNotGiven(t *testing.T) {
	dir := t.TempDir()
	home := &fakeCollection{name: "home", material: map[string]secret.Material{}}
	home.set(item("home", "h-1", "NAS", "nas.home.example"))
	office := &fakeCollection{name: "office", material: map[string]secret.Material{}}
	w := manySources(t, dir, map[string]*fakeCollection{"home": home, "office": office}, &syncBuffer{})
	for _, src := range []SecretSource{namedSource("home", "vault.home.example"), namedSource("office", "vault.office.example")} {
		if err := w.AddSecretSource(src, testCreds, AddSource); err != nil {
			t.Fatal(err)
		}
	}
	w.SyncSecrets(t.Context())
	allow(t, w, "secret/nas")
	good, err := os.ReadFile(filepath.Join(dir, permissionsFile))
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, permissionsFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	home.set()
	office.set(item("office", "o-1", "NAS", "nas.office.example"))
	w.SyncSecrets(t.Context())
	aliases, _ := readSecretAliases(dir)
	if aliases.Aliases["home"]["h-1"] != "nas" || aliases.Aliases["office"]["o-1"] != "nas-office" {
		t.Fatalf("with the rules stuck: %+v", aliases.Aliases)
	}

	if err := os.WriteFile(filepath.Join(dir, permissionsFile), good, 0o600); err != nil {
		t.Fatal(err)
	}
	w.SyncSecrets(t.Context())
	if rulesOn(t, dir, "secret/nas") != 0 {
		t.Fatal("the stale rule stayed once it could be dropped")
	}
	aliases, _ = readSecretAliases(dir)
	if _, ok := aliases.Aliases["home"]["h-1"]; ok || aliases.Aliases["office"]["o-1"] != "nas-office" {
		t.Fatalf("after the rules went: %+v", aliases.Aliases)
	}
}

// Removing one source takes its credentials, nodes, aliases and rules, and nothing of the other's.
func TestSecretSources_RemoveOneLeavesTheOther(t *testing.T) {
	dir := t.TempDir()
	home := &fakeCollection{name: "home", material: map[string]secret.Material{}}
	home.set(item("home", "h-1", "Grafana", "grafana.home.example"))
	office := &fakeCollection{name: "office", material: map[string]secret.Material{}}
	office.set(item("office", "o-1", "Grafana", "grafana.office.example"))
	w := manySources(t, dir, map[string]*fakeCollection{"home": home, "office": office}, &syncBuffer{})
	if err := w.AddSecretSource(namedSource("home", "vault.home.example"), testCreds, AddSource); err != nil {
		t.Fatal(err)
	}
	if err := w.AddSecretSource(namedSource("office", "vault.office.example"), officeCreds, AddSource); err != nil {
		t.Fatal(err)
	}
	w.SyncSecrets(t.Context())
	allow(t, w, "secret/grafana")
	allow(t, w, "secret/grafana-office")

	if err := w.RemoveSecretSource("home"); err != nil {
		t.Fatal(err)
	}
	tree := w.perms.cur.Load().tree
	if _, ok := tree.Node("secret/grafana"); ok || rulesOn(t, dir, "secret/grafana") != 0 {
		t.Fatal("the removed source's item or its rule stayed")
	}
	if n, ok := tree.Node("secret/grafana-office"); !ok || n.From != "office:o-1" || rulesOn(t, dir, "secret/grafana-office") != 1 {
		t.Fatalf("the other source's item: %+v, %v", n, ok)
	}
	if c := tree.Decide(permtree.Chat, "secret/grafana-office", []string{"grafana.office.example"}, t0()); c != permtree.Allow {
		t.Fatalf("the other source's rule: %s", c)
	}
	aliases, _ := readSecretAliases(dir)
	if _, ok := aliases.Aliases["home"]; ok || aliases.Aliases["office"]["o-1"] != "grafana-office" {
		t.Fatalf("aliases after the removal: %+v", aliases.Aliases)
	}
	for _, field := range bitwardenFields {
		if _, ok := w.sec.vault.Get(sourceKey("home", field)); ok {
			t.Fatalf("the removed source's %s stayed", field)
		}
		if _, ok := w.sec.vault.Get(sourceKey("office", field)); !ok {
			t.Fatalf("the other source's %s went", field)
		}
	}
	if list, _ := w.SecretSources(); len(list) != 1 || list[0].Name != "office" || list[0].State != SourceConnected {
		t.Fatalf("sources after the removal: %+v", list)
	}
}

// A workspace configured before sources had names has one source named "bitwarden" in secrets.json,
// its aliases under that name and rules on them. It opens as it was: the same nodes, from the same
// references, with the same rules; a second source added beside it changes none of that.
func TestSecretSources_TheSourceNamedBitwardenKeepsItsAliasesAndRules(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(secretsFile, `{"version": 1, "sources": [{"name": "bitwarden", "type": "bitwarden", "url": "https://vault.home.example", "collection": "nocturn"}]}`)
	write(aliasesFile, `{"version": 1, "aliases": {"bitwarden": {"id-1": "grafana", "id-2": "router-2"}}}`)
	if err := writeRules(filepath.Join(dir, permissionsFile), []permtree.Rule{
		{Node: "secret/grafana", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.SourceOwner},
		{Node: "secret/router-2", Holder: permtree.Agent("backup"), Cell: permtree.Ask, Source: permtree.SourceOwner},
	}); err != nil {
		t.Fatal(err)
	}
	legacy := &fakeCollection{material: map[string]secret.Material{}}
	legacy.set(
		item(sourceBitwarden, "id-1", "Grafana", "grafana.home.example"),
		item(sourceBitwarden, "id-2", "Router", "router.home.example"),
	)
	office := &fakeCollection{name: "office", material: map[string]secret.Material{}}
	office.set(item("office", "o-1", "Grafana", "grafana.office.example"))
	w := manySources(t, dir, map[string]*fakeCollection{sourceBitwarden: legacy, "office": office}, &syncBuffer{})
	for _, field := range bitwardenFields { // the credentials as `nocturn secret source add bitwarden` stored them
		if err := w.sec.vault.Set(SourceKeyPrefix+"bitwarden/"+field, []byte("old-"+field)); err != nil {
			t.Fatal(err)
		}
	}
	w.SyncSecrets(t.Context())

	check := func(when string) {
		t.Helper()
		tree := w.perms.cur.Load().tree
		for alias, from := range map[string]string{"grafana": "bitwarden:id-1", "router-2": "bitwarden:id-2"} {
			if n, ok := tree.Node("secret/" + alias); !ok || n.From != from {
				t.Fatalf("%s: secret/%s = %+v, %v", when, alias, n, ok)
			}
		}
		if c := tree.Decide(permtree.Chat, "secret/grafana", []string{"grafana.home.example"}, t0()); c != permtree.Allow {
			t.Fatalf("%s: the chat's allow on secret/grafana is %s", when, c)
		}
		if rulesOn(t, dir, "secret/router-2") != 1 {
			t.Fatalf("%s: the agent's rule on secret/router-2 went", when)
		}
	}
	check("opened")
	if list, _ := w.SecretSources(); len(list) != 1 || list[0].Name != sourceBitwarden || list[0].State != SourceConnected {
		t.Fatalf("the source named bitwarden: %+v", list)
	}

	if err := w.AddSecretSource(namedSource("office", "vault.office.example"), officeCreds, AddSource); err != nil {
		t.Fatal(err)
	}
	if err := w.SyncSecretSource(t.Context(), "office"); err != nil {
		t.Fatal(err)
	}
	check("beside a second source")
	if n, ok := w.perms.cur.Load().tree.Node("secret/grafana-office"); !ok || n.From != "office:o-1" {
		t.Fatalf("the second source's Grafana: %+v, %v", n, ok)
	}
}

// An add names its source; a name is one the references can carry and not the vault's or the
// extensions' group; a taken one is refused unless the add replaces, and a replace needs one taken.
func TestSecretSources_Names(t *testing.T) {
	w, dir, _ := daemonWorkspace(t, func(bitwarden.Config) (mirrored, error) { return nil, bitwarden.ErrLocked })
	for _, name := range []string{"", "vault", "ext", "Home", "home_vault", "a/b", "-home", strings.Repeat("a", 33)} {
		if err := w.AddSecretSource(namedSource(name, "vault.home.example"), testCreds, AddSource); err == nil {
			t.Errorf("source name %q was taken", name)
		}
	}
	if err := w.AddSecretSource(namedSource("home", "vault.home.example"), testCreds, ReplaceSource); err == nil {
		t.Fatal("replaced a source that is not configured")
	}
	if cfg, _ := readSecretsConfig(dir); len(cfg.Sources) != 0 {
		t.Fatalf("configured: %+v", cfg.Sources)
	}
	if _, ok := w.sec.vault.Get(sourceKey("home", "master_password")); ok {
		t.Fatal("a refused add stored a credential")
	}
	for _, name := range []string{"home", "office", "bitwarden"} {
		if err := w.AddSecretSource(namedSource(name, "vault."+name+".example"), testCreds, AddSource); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	moved := namedSource("office", "vault2.office.example")
	if err := w.AddSecretSource(moved, officeCreds, ReplaceSource); err != nil {
		t.Fatal(err)
	}
	cfg, _ := readSecretsConfig(dir)
	var names []string
	for _, s := range cfg.Sources {
		names = append(names, s.Name)
	}
	if !slices.Equal(names, []string{"home", "office", "bitwarden"}) || !cfg.Sources[1].equal(moved) {
		t.Fatalf("sources after a replace: %+v", cfg.Sources)
	}
	if v, _ := w.sec.vault.Get(sourceKey("office", "master_password")); string(v) != officeCreds["master_password"] {
		t.Fatal("the replace kept the old master password")
	}
	if v, _ := w.sec.vault.Get(sourceKey("home", "master_password")); string(v) != testCreds["master_password"] {
		t.Fatal("the replace touched another source's credentials")
	}
}

func TestDefaultSourceName(t *testing.T) {
	for _, tc := range []struct{ url, collection, want string }{
		{"https://vault.example.org", "Home", "vault-home"},
		{"https://bitwarden.office.example/", "Ops Team", "bitwarden-ops-team"},
		{"http://127.0.0.1:8080", "nocturn", "127-0-0-1-nocturn"},
		{"https://home.example", "home", "home"},
		{"https://vault.example", "", "source"},
		{"https://vault.example", "c1f0e6a2-4b7d-4e8a-9f3c-2d5b6a7e8f90", "vault-c1f0e6a2-4b7d-4e8a-9f3c-2d"},
	} {
		got := DefaultSourceName(sourceBitwarden, map[string]string{"url": tc.url, "collection": tc.collection})
		if got != tc.want || !ValidSourceName(got) {
			t.Errorf("DefaultSourceName(%q, %q) = %q, want %q", tc.url, tc.collection, got, tc.want)
		}
	}
}

func TestAliasFor(t *testing.T) {
	taken := map[string]string{"vault": "", "ext": "", "router": "home", "router-office": "home", "nas": "office"}
	for _, tc := range []struct{ base, source, want string }{
		{"grafana", "office", "grafana"},
		{"router", "office", "router-office-2"}, // home holds both "router" and "router-office"
		{"router", "home", "router-2"},
		{"nas", "home", "nas-home"},
		{"vault", "home", "vault-2"},
	} {
		if got := aliasFor(tc.base, tc.source, taken); got != tc.want {
			t.Errorf("aliasFor(%q, %q) = %q, want %q", tc.base, tc.source, got, tc.want)
		}
	}
}

// Renaming a source, and changing how often it syncs, takes no credential: they move in the vault
// under the new name, its items keep their aliases and every rule on them, a credential that
// referenced one of its items follows it, and the other source is untouched. No credential shows in
// the log, the files or the listing.
func TestSecretSources_EditKeepsAliasesAndRules(t *testing.T) {
	dir := t.TempDir()
	home := &fakeCollection{name: "home", material: map[string]secret.Material{}}
	home.set(item("home", "h-1", "Router", "router.home.example"))
	office := &fakeCollection{name: "office", material: map[string]secret.Material{}}
	office.set(item("office", "o-1", "Router", "router.office.example"))
	logs := &syncBuffer{}
	colls := map[string]*fakeCollection{"home": home, "house": home, "office": office}
	w := manySources(t, dir, colls, logs)
	if err := w.AddSecretSource(namedSource("home", "vault.home.example"), testCreds, AddSource); err != nil {
		t.Fatal(err)
	}
	if err := w.AddSecretSource(namedSource("office", "vault.office.example"), officeCreds, AddSource); err != nil {
		t.Fatal(err)
	}
	w.SyncSecrets(t.Context())
	allow(t, w, "secret/router")
	allow(t, w, "secret/router-office")
	if err := os.MkdirAll(filepath.Join(dir, "extensions", "grafana"), 0o700); err != nil {
		t.Fatal(err)
	}
	shard, err := secret.OpenShard(w.sec.master, dir, "test", "extensions/grafana")
	if err != nil {
		t.Fatal(err)
	}
	if err := shard.Set("ext:grafana@router.home.example/token"+CredentialRefSuffix, []byte("home:h-1")); err != nil {
		t.Fatal(err)
	}

	home.set(item("house", "h-1", "Router", "router.home.example")) // a client opened as "house" names its items so
	now, err := w.UpdateSecretSource("home", SourceEdit{Name: new("house"), Sync: new("10m")})
	if err != nil || now != "house" {
		t.Fatalf("rename: %q, %v", now, err)
	}
	if err := w.SyncSecretSource(t.Context(), "house"); err != nil {
		t.Fatal(err)
	}

	tree := w.perms.cur.Load().tree
	if n, ok := tree.Node("secret/router"); !ok || n.From != "house:h-1" {
		t.Fatalf("after the rename secret/router = %+v, %v", n, ok)
	}
	if c := tree.Decide(permtree.Chat, "secret/router", []string{"router.home.example"}, t0()); c != permtree.Allow {
		t.Fatalf("the rule on the renamed source's item: %s", c)
	}
	if n, ok := tree.Node("secret/router-office"); !ok || n.From != "office:o-1" || rulesOn(t, dir, "secret/router-office") != 1 {
		t.Fatalf("the other source's item: %+v, %v", n, ok)
	}
	aliases, _ := readSecretAliases(dir)
	if _, ok := aliases.Aliases["home"]; ok || aliases.Aliases["house"]["h-1"] != "router" {
		t.Fatalf("aliases after the rename: %+v", aliases.Aliases)
	}
	for _, field := range bitwardenFields {
		if _, ok := w.sec.vault.Get(sourceKey("home", field)); ok {
			t.Fatalf("the %s stayed under the old name", field)
		}
	}
	if v, _ := w.sec.vault.Get(sourceKey("house", "master_password")); string(v) != testCreds["master_password"] {
		t.Fatal("the master password did not follow the rename")
	}
	cfg, _ := readSecretsConfig(dir)
	if len(cfg.Sources) != 2 || cfg.Sources[0].Name != "house" || cfg.Sources[0].Sync != "10m" || cfg.Sources[0].Settings["url"] != "https://vault.home.example" {
		t.Fatalf("sources after the edit: %+v", cfg.Sources)
	}
	shard, _ = secret.OpenShard(w.sec.master, dir, "test", "extensions/grafana")
	if ref, _ := shard.Get("ext:grafana@router.home.example/token" + CredentialRefSuffix); string(ref) != "house:h-1" {
		t.Fatalf("the credential's reference is %q", ref)
	}
	list, _ := w.SecretSources()
	if len(list) != 2 || list[0].Name != "house" || list[0].State != SourceConnected || !list[0].Complete() {
		t.Fatalf("sources after the edit: %+v", list)
	}
	seen := logs.String() + readAll(t, dir) + fmt.Sprintf("%+v", list)
	for _, v := range append(testCreds.values(), officeCreds.values()...) {
		if strings.Contains(seen, v) {
			t.Errorf("%q shows in the log, the files or the listing", v)
		}
	}
}

// An edit carries no credential, so it cannot take a source to another server; nor rename it onto a
// name that is taken or no name. A refused edit writes nothing.
func TestSecretSources_EditRefusals(t *testing.T) {
	w, dir, _ := daemonWorkspace(t, func(bitwarden.Config) (mirrored, error) { return nil, bitwarden.ErrLocked })
	for _, name := range []string{"home", "office"} {
		if err := w.AddSecretSource(namedSource(name, "vault."+name+".example"), testCreds, AddSource); err != nil {
			t.Fatal(err)
		}
	}
	before, _ := os.ReadFile(filepath.Join(dir, secretsFile))
	for _, tc := range []struct {
		edit SourceEdit
		want string
	}{
		{SourceEdit{Settings: map[string]string{"url": "https://vault.elsewhere.example"}}, "a new server needs the credentials again"},
		{SourceEdit{Settings: map[string]string{"url": "https://vault.elsewhere.example"}, Name: new("elsewhere")}, "a new server"},
		{SourceEdit{Name: new("office")}, `a source named "office" is configured already`},
		{SourceEdit{Name: new("vault")}, `source name "vault"`},
		{SourceEdit{Settings: map[string]string{"collection": " "}}, `"collection" is required`},
		{SourceEdit{Settings: map[string]string{"colour": "red"}}, `"colour" is not declared`},
	} {
		if _, err := w.UpdateSecretSource("home", tc.edit); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%+v: %v, want %q", tc.edit, err, tc.want)
		}
	}
	if _, err := w.UpdateSecretSource("garden", SourceEdit{Sync: new("1m")}); err == nil {
		t.Error("edited a source that is not configured")
	}
	if after, _ := os.ReadFile(filepath.Join(dir, secretsFile)); string(after) != string(before) {
		t.Fatalf("a refused edit wrote %s", after)
	}
	if now, err := w.UpdateSecretSource("home", SourceEdit{Settings: map[string]string{"url": "https://vault.home.example", "organization": ""}}); err != nil || now != "home" {
		t.Fatalf("an edit that changes nothing: %q, %v", now, err)
	}
}

// A secrets.json written before providers kept a Bitwarden source's url, collection and organization
// beside its name: they are read as its settings, and the next write keeps them there.
func TestSecretSources_ReadsVersionOne(t *testing.T) {
	dir := t.TempDir()
	legacy := `{"version":1,"sources":[{"name":"vault-home","type":"bitwarden","url":"https://vault.home.example",` +
		`"collection":"nocturn","organization":"Home","sync":"10m"}]}`
	if err := os.WriteFile(filepath.Join(dir, secretsFile), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := readSecretsConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := SecretSource{Name: "vault-home", Type: sourceBitwarden, Sync: "10m", Settings: map[string]string{
		"url": "https://vault.home.example", "collection": "nocturn", "organization": "Home",
	}}
	if len(cfg.Sources) != 1 || !cfg.Sources[0].equal(want) {
		t.Fatalf("read %+v", cfg.Sources)
	}
	if _, err := cfg.Sources[0].validate(); err != nil {
		t.Fatalf("the read source does not validate: %v", err)
	}
	if err := writeSecretsConfig(dir, cfg); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, secretsFile))
	if !strings.Contains(string(data), `"settings"`) || strings.Contains(string(data), `"url": "https`) && !strings.Contains(string(data), `"settings": {`) {
		t.Fatalf("written as %s", data)
	}
	again, err := readSecretsConfig(dir)
	if err != nil || len(again.Sources) != 1 || !again.Sources[0].equal(want) {
		t.Fatalf("read back %+v, %v", again.Sources, err)
	}
}
