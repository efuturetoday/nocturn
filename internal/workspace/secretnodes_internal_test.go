package workspace

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/egress"
	"github.com/efuturetoday/nocturn/internal/mcp"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/secret/bitwarden"
)

// fakeCollection stands in for a Bitwarden collection: items and their material, changed by a test
// between syncs.
type fakeCollection struct {
	name     string // the source it stands in for, "bitwarden" when empty
	mu       sync.Mutex
	items    []secret.Item
	material map[string]secret.Material
	revision int
	seen     int
	locked   bool
}

func (f *fakeCollection) Name() string {
	if f.name == "" {
		return sourceBitwarden
	}
	return f.name
}

func (f *fakeCollection) List(context.Context) ([]secret.Item, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.items), nil
}

func (f *fakeCollection) Search(ctx context.Context, q string) ([]secret.Item, error) {
	return f.List(ctx)
}

func (f *fakeCollection) Resolve(_ context.Context, ref secret.Ref) (secret.Material, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.locked {
		return nil, bitwarden.ErrLocked
	}
	if m, ok := f.material[ref.String()]; ok {
		return m, nil
	}
	return nil, secret.ErrNotFound
}

func (f *fakeCollection) Refresh(context.Context) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	changed := f.revision != f.seen
	f.seen = f.revision
	return changed, nil
}

func (f *fakeCollection) Skipped() []secret.Skipped { return nil }

func (f *fakeCollection) Lock() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.locked = true
}

// set replaces the collection's items, as an owner moving items in and out of it.
func (f *fakeCollection) set(items ...secret.Item) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items = items
	f.revision++
}

// secretWorkspace opens a workspace whose Bitwarden source is coll, with the source configured as
// `nocturn secret source add` configures it.
func secretWorkspace(t *testing.T, coll *fakeCollection, appr gate.Approver) (*Workspace, string) {
	t.Helper()
	var opened []bitwarden.Config
	standIn(t, func(_ context.Context, _ string, cfg bitwarden.Config, _ *slog.Logger) (mirrored, error) {
		opened = append(opened, cfg)
		coll.mu.Lock()
		coll.locked = false
		coll.mu.Unlock()
		return coll, nil
	})

	dir := t.TempDir()
	master, err := secret.DeriveMaster("secret-nodes", []byte("0123456789abcdef"), secret.WithWorkFactor(10))
	if err != nil {
		t.Fatal(err)
	}
	vault, err := OpenVault(master, dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	src := SecretSource{Name: sourceBitwarden, Type: sourceBitwarden, Settings: map[string]string{"url": "https://vault.home.example", "collection": "nocturn"}}
	creds := SourceCredentials{"client_id": "user.1", "client_secret": "client-secret-value", "email": "nocturn@home.example", "master_password": "master-password-value"}
	if err := AddSecretSource(dir, vault, src, creds, AddSource); err != nil {
		t.Fatal(err)
	}
	w, err := Open(Host{LLM: noLLM{}, Master: master, Approver: appr, Log: slog.New(slog.DiscardHandler)}, "test", dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.Close)
	w.SyncSecrets(t.Context())
	if len(opened) != 1 || opened[0].MasterPassword != "master-password-value" || opened[0].Collection != "nocturn" {
		t.Fatalf("the source was opened with %+v", opened)
	}
	return w, dir
}

type noLLM struct{}

func (noLLM) Next(context.Context, []agentkit.Message, []agentkit.ToolSpec) (agentkit.Step, error) {
	return agentkit.Step{Answer: "ok"}, nil
}

// callAs calls a tool of the workspace as h would: through the toolset, under the gate.
func callAs(w *Workspace, h permtree.Holder, appr gate.Approver, tool, args string) (string, error) {
	ctx := gate.With(permtree.WithHolder(context.Background(), h), w.perms, w.perms, appr)
	return w.snapshot().tools.Call(ctx, tool, args)
}

// echoServer answers with the headers it was sent, and records them.
func echoServer(t *testing.T) (*httptest.Server, func() http.Header) {
	t.Helper()
	var mu sync.Mutex
	var last http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		last = r.Header.Clone()
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(r.Header)
	}))
	t.Cleanup(srv.Close)
	return srv, func() http.Header {
		mu.Lock()
		defer mu.Unlock()
		return last
	}
}

func hostPort(t *testing.T, raw string) (host, port string) {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u.Hostname(), u.Port()
}

// The collection is the list: each item a node with an alias from its name (collisions suffixed),
// its exact hosts as destinations, ask in a chat and off for everyone else; an item without a host
// is shown but cannot be used; a rename keeps the alias; an item taken out takes its rules along.
func TestSecretNodes_MirrorTheCollection(t *testing.T) {
	coll := &fakeCollection{material: map[string]secret.Material{}}
	coll.set(
		secret.Item{Ref: secret.Ref{Source: "bitwarden", Item: "id-1"}, Name: "Portainer API", Type: secret.ItemNote,
			Destinations: []secret.Destination{{Scheme: "https", Host: "Portainer.Home.Example"}}},
		secret.Item{Ref: secret.Ref{Source: "bitwarden", Item: "id-2"}, Name: "portainer api!", Type: secret.ItemLogin,
			Destinations: []secret.Destination{{Host: "portainer.home.example", Port: "9443"}}},
		secret.Item{Ref: secret.Ref{Source: "bitwarden", Item: "id-3"}, Name: "Vault", Type: secret.ItemLogin},
	)
	w, dir := secretWorkspace(t, coll, nil)
	tree := w.perms.cur.Load().tree
	n, ok := tree.Node("secret/portainer-api")
	if !ok || !slices.Equal(n.Destinations, []string{"portainer.home.example"}) || n.From != "bitwarden:id-1" {
		t.Fatalf("secret/portainer-api = %+v, %v", n, ok)
	}
	if n, ok := tree.Node("secret/portainer-api-2"); !ok || !slices.Equal(n.Destinations, []string{"portainer.home.example:9443"}) {
		t.Fatalf("the colliding item: %+v, %v", n, ok)
	}
	if _, ok := tree.Node("secret/vault-2"); !ok {
		t.Fatal("an item named like the vault's group did not get a suffix")
	}
	if !tree.Offers(permtree.Chat, "secret/portainer-api", t0()) || tree.Offers(permtree.Agent("backup"), "secret/portainer-api", t0()) {
		t.Fatal("not ask in a chat and off for an agent")
	}
	if tree.Offers(permtree.Chat, "secret/vault-2", t0()) {
		t.Fatal("an item without a host is offered")
	}
	if c := tree.Decide(permtree.Chat, "secret/portainer-api", []string{"portainer.home.example"}, t0()); c != permtree.Ask {
		t.Fatalf("chat's default %s, want ask", c)
	}

	if err := w.perms.set(permtree.Rule{Node: "secret/portainer-api", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.SourceOwner}); err != nil {
		t.Fatal(err)
	}
	if err := w.perms.set(permtree.Rule{Node: "secret/portainer-api-2", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.SourceOwner}); err != nil {
		t.Fatal(err)
	}
	coll.set(
		secret.Item{Ref: secret.Ref{Source: "bitwarden", Item: "id-2"}, Name: "Renamed", Type: secret.ItemLogin,
			Destinations: []secret.Destination{{Host: "portainer.home.example", Port: "9443"}}},
	)
	w.SyncSecrets(t.Context())
	tree = w.perms.cur.Load().tree
	if _, ok := tree.Node("secret/portainer-api-2"); !ok {
		t.Fatal("a renamed item lost its alias")
	}
	if _, ok := tree.Node("secret/portainer-api"); ok {
		t.Fatal("an item taken out of the collection is still a node")
	}
	rules, err := readRules(filepath.Join(dir, permissionsFile))
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(rules, func(r permtree.Rule) bool { return r.Node == "secret/portainer-api" }) ||
		!slices.ContainsFunc(rules, func(r permtree.Rule) bool { return r.Node == "secret/portainer-api-2" }) {
		t.Fatalf("rules after the removal: %+v", rules)
	}
	// A new item gets a free alias, not the one the removed item had.
	coll.set(secret.Item{Ref: secret.Ref{Source: "bitwarden", Item: "id-4"}, Name: "Portainer API", Type: secret.ItemNote})
	w.SyncSecrets(t.Context())
	if _, ok := w.perms.cur.Load().tree.Node("secret/portainer-api"); !ok {
		t.Fatal("a freed alias was not given again")
	}
}

// http_read as: a chat allowed the secret gets the item's header on a request to its destination,
// the echo is redacted, another host is refused, and an agent or a remote device without a rule
// cannot use it at all. secret_list names it, never its value.
func TestSecretNodes_UseByAlias(t *testing.T) {
	srv, seen := echoServer(t)
	host, port := hostPort(t, srv.URL)
	coll := &fakeCollection{material: map[string]secret.Material{
		"bitwarden:router": secret.Login{Username: "admin", Password: []byte("router-password")},
	}}
	coll.set(secret.Item{Ref: secret.Ref{Source: "bitwarden", Item: "router"}, Name: "Router", Type: secret.ItemLogin,
		Destinations: []secret.Destination{{Scheme: "http", Host: host, Port: port}}})
	appr := &answerer{recall: gate.RecallNever}
	w, _ := secretWorkspace(t, coll, appr)
	for _, r := range []permtree.Rule{
		{Node: "builtin/http_read", Target: "*", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.SourceOwner},
		{Node: "builtin/http_read", Target: "*", Holder: permtree.Agent("backup"), Cell: permtree.Allow, Source: permtree.SourceOwner},
	} {
		if err := w.perms.set(r); err != nil {
			t.Fatal(err)
		}
	}

	out, err := callAs(w, permtree.InChat("c1"), appr, "http_read", `{"url":"`+srv.URL+`/","as":"router"}`)
	if err != nil {
		t.Fatalf("http_read as router: %v", err)
	}
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("admin:router-password"))
	if got := seen().Get("Authorization"); got != want {
		t.Fatalf("the server saw Authorization %q", got)
	}
	if strings.Contains(out, "router-password") || strings.Contains(out, want[len("Basic "):]) {
		t.Fatalf("the echo reached the model: %s", out)
	}
	if appr.count() != 1 {
		t.Fatalf("asked %d times, want once (the chat's default is ask)", appr.count())
	}

	other := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
	if _, err := callAs(w, permtree.InChat("c1"), appr, "http_read", `{"url":"`+other+`/","as":"router"}`); err == nil {
		t.Fatal("the secret went to a host that is not its destination")
	}
	if _, err := callAs(w, permtree.Agent("backup"), appr, "http_read", `{"url":"`+srv.URL+`/","as":"router"}`); err == nil {
		t.Fatal("an agent without a rule used the secret")
	}
	if _, err := callAs(w, permtree.Remote("laptop"), appr, "http_read", `{"url":"`+srv.URL+`/","as":"router"}`); err == nil {
		t.Fatal("a remote device without a rule used the secret")
	}

	list, err := callAs(w, permtree.InChat("c1"), appr, toolSecretList, `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(list, `"alias":"router"`) || !strings.Contains(list, `"type":"login"`) || strings.Contains(list, "admin") {
		t.Fatalf("secret_list: %s", list)
	}
	if err := w.perms.set(permtree.Rule{Node: "secret/router", Holder: permtree.Chat, Cell: permtree.Off, Source: permtree.SourceOwner}); err != nil {
		t.Fatal(err)
	}
	if list, _ := callAs(w, permtree.InChat("c1"), appr, toolSecretList, `{}`); strings.Contains(list, "router") {
		t.Fatalf("an Off secret is listed: %s", list)
	}
}

// An extension's credential is a node its own code is given at first sight, and the injector asks
// that cell: set Off, the credential stops riding.
func TestSecretNodes_ExtensionCredential(t *testing.T) {
	srv, seen := echoServer(t)
	coll := &fakeCollection{material: map[string]secret.Material{}}
	w, dir := secretWorkspace(t, coll, nil)
	writeCredentialSkill(t, dir, "house", srv.URL)
	key := "ext:house@" + strings.TrimPrefix(srv.URL, "http://") + "/token"
	shard, err := secret.OpenShard(w.sec.master, dir, "test", "extensions/house")
	if err != nil {
		t.Fatal(err)
	}
	if err := shard.Set(key, []byte("house-token-value")); err != nil {
		t.Fatal(err)
	}
	if err := w.Reload(); err != nil {
		t.Fatal(err)
	}
	node := "secret/ext/house/token"
	rules, _ := readRules(filepath.Join(dir, permissionsFile))
	if !slices.ContainsFunc(rules, func(r permtree.Rule) bool {
		return r.Node == node && r.Holder == permtree.Extension("house") && r.Cell == permtree.Allow && r.Source == permtree.InstalledWith("house")
	}) {
		t.Fatalf("no install rule: %+v", rules)
	}
	if err := w.perms.set(permtree.Rule{Node: "builtin/http_read", Target: "*", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.SourceOwner}); err != nil {
		t.Fatal(err)
	}
	if _, err := callAs(w, permtree.InChat("c1"), nil, "http_read", `{"url":"`+srv.URL+`/"}`); err != nil {
		t.Fatal(err)
	}
	if got := seen().Get("Authorization"); got != "Bearer house-token-value" {
		t.Fatalf("the skill's credential did not ride: %q", got)
	}
	if err := w.perms.set(permtree.Rule{Node: node, Holder: permtree.Extension("house"), Cell: permtree.Off, Source: permtree.SourceOwner}); err != nil {
		t.Fatal(err)
	}
	if err := w.Reload(); err != nil { // the owner's Off survives a pass: no rule is written over it
		t.Fatal(err)
	}
	if _, err := callAs(w, permtree.InChat("c1"), nil, "http_read", `{"url":"`+srv.URL+`/"}`); err == nil {
		t.Fatal("a credential its extension's column is Off for still rode")
	}
	if _, err := w.ext.perms.forgetExtension("house", nil); err != nil {
		t.Fatal(err)
	}
	rules, _ = readRules(filepath.Join(dir, permissionsFile))
	if slices.ContainsFunc(rules, func(r permtree.Rule) bool { return r.Node == node }) {
		t.Fatalf("removing the extension left rules on its credential: %+v", rules)
	}
}

// An entry of nocturn's own vault is secret/vault/<name> with the hosts the owner set, used like any
// other secret; one without a host is shown and not offered.
func TestSecretNodes_VaultEntry(t *testing.T) {
	srv, seen := echoServer(t)
	coll := &fakeCollection{material: map[string]secret.Material{}}
	w, dir := secretWorkspace(t, coll, nil)
	host := strings.TrimPrefix(srv.URL, "http://")
	if err := SetVaultSecret(dir, w.sec.vault, "grafana", []byte("grafana-token"), VaultSecret{Destinations: []string{host}, Header: "X-Grafana-Key"}); err != nil {
		t.Fatal(err)
	}
	if err := SetVaultSecret(dir, w.sec.vault, "nowhere", []byte("nowhere-token"), VaultSecret{}); err != nil {
		t.Fatal(err)
	}
	w.SyncSecrets(t.Context())
	tree := w.perms.cur.Load().tree
	if tree.Offers(permtree.Chat, "secret/vault/nowhere", t0()) {
		t.Fatal("a vault entry without a host is offered")
	}
	if _, ok := tree.Node("secret/vault/" + sourceKey("bitwarden", "master_password")); ok {
		t.Fatal("a source's own credential is a node")
	}
	for _, r := range []permtree.Rule{
		{Node: "builtin/http_write", Target: "*", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.SourceOwner},
		{Node: "secret/vault/grafana", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.SourceOwner},
	} {
		if err := w.perms.set(r); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := callAs(w, permtree.InChat("c1"), nil, "http_write", `{"url":"`+srv.URL+`/","body":"{}","as":"vault/grafana"}`); err != nil {
		t.Fatal(err)
	}
	if got := seen().Get("X-Grafana-Key"); got != "grafana-token" {
		t.Fatalf("X-Grafana-Key %q", got)
	}
	if err := RemoveVaultSecret(dir, w.sec.vault, "grafana"); err != nil {
		t.Fatal(err)
	}
	rules, _ := readRules(filepath.Join(dir, permissionsFile))
	if slices.ContainsFunc(rules, func(r permtree.Rule) bool { return r.Node == "secret/vault/grafana" }) {
		t.Fatal("the removed entry's rules stayed")
	}
}

// A source whose credentials cannot unlock it is shown as locked, and the workspace runs on.
func TestSecretNodes_LockedSourceDoesNotStopTheWorkspace(t *testing.T) {
	coll := &fakeCollection{material: map[string]secret.Material{}}
	w, _ := secretWorkspace(t, coll, nil)
	standIn(t, func(context.Context, string, bitwarden.Config, *slog.Logger) (mirrored, error) {
		return nil, bitwarden.ErrLocked
	})
	w.named.lock()
	w.SyncSecrets(t.Context())
	if list, err := w.SecretSources(); err != nil || len(list) != 1 || list[0].State != SourceLocked || list[0].Reason == "" {
		t.Fatalf("sources %+v, %v", list, err)
	}
	if _, err := callAs(w, permtree.InChat("c1"), nil, "time_now", `{}`); err != nil {
		t.Fatal(err)
	}
}

func t0() time.Time { return time.Now() }

// writeCredentialSkill installs a skill whose credential is bound to baseURL's host, for the model's calls.
func writeCredentialSkill(t *testing.T, wsDir, name, baseURL string) {
	t.Helper()
	dir := filepath.Join(wsDir, "extensions", name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"SKILL.md":      "---\nname: " + name + "\ndescription: The household server.\n---\nCall {{config.base_url}}.\n",
		"manifest.json": `{"config":[{"name":"base_url","type":"url"}],"credentials":[{"name":"token","host":"{{config.base_url}}","header":"Authorization","prefix":"Bearer ","audience":"model"}]}`,
		"config.json":   `{"base_url":"` + baseURL + `"}`,
	}
	for f, body := range files {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// A credential may point at a source item instead of holding a copy: the item's value rides, and an
// echo of it is redacted although no store holds it.
func TestSecretNodes_CredentialReferencesASourceItem(t *testing.T) {
	srv, seen := echoServer(t)
	coll := &fakeCollection{material: map[string]secret.Material{
		"bitwarden:house-item": secret.Token{Value: []byte("token-from-the-collection")},
	}}
	w, dir := secretWorkspace(t, coll, nil)
	writeCredentialSkill(t, dir, "house", srv.URL)
	key := "ext:house@" + strings.TrimPrefix(srv.URL, "http://") + "/token"
	shard, err := secret.OpenShard(w.sec.master, dir, "test", "extensions/house")
	if err != nil {
		t.Fatal(err)
	}
	if err := shard.Set(key+CredentialRefSuffix, []byte("bitwarden:house-item")); err != nil {
		t.Fatal(err)
	}
	if err := w.Reload(); err != nil {
		t.Fatal(err)
	}
	if n, _ := w.perms.cur.Load().tree.Node("secret/ext/house/token"); n.From != "bitwarden:house-item" {
		t.Fatalf("the node's source is %q", n.From)
	}
	if err := w.perms.set(permtree.Rule{Node: "builtin/http_read", Target: "*", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.SourceOwner}); err != nil {
		t.Fatal(err)
	}
	out, err := callAs(w, permtree.InChat("c1"), nil, "http_read", `{"url":"`+srv.URL+`/"}`)
	if err != nil {
		t.Fatal(err)
	}
	if got := seen().Get("Authorization"); got != "Bearer token-from-the-collection" {
		t.Fatalf("Authorization %q", got)
	}
	if strings.Contains(out, "token-from-the-collection") {
		t.Fatalf("the echo reached the model: %s", out)
	}
}

// A server's connection uses the secret it names only where its own column allows it, which
// declaring the server sets; nobody is asked for it.
func TestSecretNodes_ConnectionSecret(t *testing.T) {
	coll := &fakeCollection{material: map[string]secret.Material{
		"bitwarden:ptr/X-API-Key": secret.Token{Value: []byte("portainer-api-token")},
	}}
	coll.set(secret.Item{Ref: secret.Ref{Source: "bitwarden", Item: "ptr"}, Name: "Portainer API", Type: secret.ItemNote,
		Fields: []string{"X-API-Key"}, Destinations: []secret.Destination{{Scheme: "https", Host: "portainer.home.example"}}})
	w, _ := secretWorkspace(t, coll, nil)
	u, _ := url.Parse("https://portainer.home.example/mcp")
	use := egress.SecretUse{Alias: "portainer-api", URL: u, Connection: true}
	ctx := secret.WithOwner(t.Context(), "ext:portainer")
	if _, err := w.named.Use(ctx, use); err == nil {
		t.Fatal("a server nobody declared with the secret used it")
	}
	if err := w.ext.AddMCPServer(mcp.Server{Name: "portainer", URL: "https://portainer.home.example/mcp", Secret: "portainer-api"}); err != nil {
		t.Fatal(err)
	}
	placed, err := w.named.Use(ctx, use)
	if err != nil {
		t.Fatal(err)
	}
	if placed.Header != "X-Api-Key" || placed.Value != "portainer-api-token" {
		t.Fatalf("placed %s: %s", placed.Header, placed.Value)
	}
	if _, err := w.named.Use(secret.WithOwner(t.Context(), "ext:other"), use); err == nil {
		t.Fatal("another server's connection used it")
	}
}

// An item whose URI the tree cannot hold as a host loses that destination, never the tree.
func TestSecretNodes_ABadDestinationDoesNotBreakTheTree(t *testing.T) {
	coll := &fakeCollection{material: map[string]secret.Material{}}
	coll.set(
		secret.Item{Ref: secret.Ref{Source: "bitwarden", Item: "v6"}, Name: "IPv6", Type: secret.ItemLogin,
			Destinations: []secret.Destination{{Host: "[::1]", Port: "8080"}, {Host: "ok.home.example"}}},
		secret.Item{Ref: secret.Ref{Source: "bitwarden", Item: "sp"}, Name: "Spaced", Type: secret.ItemLogin,
			Destinations: []secret.Destination{{Host: "bad host"}}},
	)
	w, _ := secretWorkspace(t, coll, nil)
	st := w.perms.cur.Load()
	if st.tree == nil {
		t.Fatalf("the tree broke: %v", st.broken)
	}
	if n, ok := st.tree.Node("secret/ipv6"); !ok || !slices.Equal(n.Destinations, []string{"ok.home.example"}) {
		t.Fatalf("secret/ipv6 = %+v, %v", n, ok)
	}
	if st.tree.Offers(permtree.Chat, "secret/spaced", t0()) {
		t.Fatal("an item without a usable host is offered")
	}
}

// A plugin's query credential is a node like a header's: it rides its plugin's own requests in the
// URL, over whatever the guest put there, and cannot be named with as.
func TestSecretNodes_QueryCredential(t *testing.T) {
	var mu sync.Mutex
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = r.URL.Query().Get("apikey")
		mu.Unlock()
		_, _ = w.Write([]byte(`{"value":1}`))
	}))
	t.Cleanup(srv.Close)
	host := strings.TrimPrefix(srv.URL, "http://")
	w, dir := secretWorkspace(t, &fakeCollection{material: map[string]secret.Material{}}, nil)
	manifest := relayPlugin(`"hosts":[` + strconv.Quote(host) + `],"credentials":[{"name":"apikey","host":` + strconv.Quote(host) + `,"query":"apikey"}],`)
	installRelay(t, dir, manifest, relayScript(srv.URL+"/?apikey=demo", srv.URL))
	shard, err := secret.OpenShard(w.sec.master, dir, "test", "extensions/relay")
	if err != nil {
		t.Fatal(err)
	}
	if err := shard.Set("ext:relay@"+host+"/apikey", []byte("stored-query-key")); err != nil {
		t.Fatal(err)
	}
	if err := w.Reload(); err != nil {
		t.Fatal(err)
	}
	if _, ok := w.perms.cur.Load().tree.Node("secret/ext/relay/apikey"); !ok {
		t.Fatal("the query credential has no node")
	}
	if err := w.perms.set(permtree.Rule{Node: "builtin/http_read", Target: "*", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.SourceOwner}); err != nil {
		t.Fatal(err)
	}
	if _, err := callAs(w, permtree.InChat("c1"), nil, "relay_get", `{"place":"home"}`); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	sent := got
	mu.Unlock()
	if sent != "stored-query-key" {
		t.Fatalf("apikey sent = %q", sent)
	}
	if err := w.perms.set(permtree.Rule{Node: "secret/ext/relay/apikey", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.SourceOwner}); err != nil {
		t.Fatal(err)
	}
	_, err = callAs(w, permtree.InChat("c1"), nil, "http_read", `{"url":"`+srv.URL+`/","as":"ext/relay/apikey"}`)
	if err == nil || !strings.Contains(err.Error(), "query") || strings.Contains(err.Error(), "stored-query-key") {
		t.Fatalf("as with a query credential: %v", err)
	}
}
