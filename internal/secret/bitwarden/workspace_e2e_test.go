package bitwarden_test

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/chat"
	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// TestVaultwardenIntoTheTree runs the whole way a secret takes, against a real server: an item put
// into the collection becomes a node of the workspace's permission tree, a chat's http_read naming
// it gets the item's Basic credentials on the request to the item's host (and never sees them, the
// echo redacted), another host is refused, a remote device without a rule cannot use it, and the item
// taken out of the collection takes its node and the rule an answer stored on it along.
//
//	docker run --rm -d --name vw-e2e -p 127.0.0.1:8080:80 -e LOGIN_RATELIMIT_MAX_BURST=100 vaultwarden/server:1.37.3
//	NOCTURN_VAULTWARDEN_URL=http://127.0.0.1:8080 go test ./internal/secret/bitwarden/ -run Vaultwarden -v
func TestVaultwardenIntoTheTree(t *testing.T) {
	base := os.Getenv(vaultwardenEnv)
	if base == "" {
		t.Skipf("%s is not set: no Vaultwarden to test against (see TestVaultwarden)", vaultwardenEnv)
	}
	vw := &vaultwarden{t: t, base: strings.TrimSuffix(base, "/"), http: &http.Client{Timeout: 30 * time.Second}}
	vw.waitAlive()

	// The service the secret is for: it records the Authorization it was sent and echoes it back.
	var mu sync.Mutex
	var seen []string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Header.Get("Authorization"))
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]string{"you_sent": r.Header.Get("Authorization")})
	}))
	defer api.Close()
	authSeen := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), seen...)
	}

	// The household's account for nocturn, its organisation, the one collection, an item in it.
	suffix := hex.EncodeToString(random(t, 6))
	acct := newAccount(t, "nocturn-tree-"+suffix+"@e2e.example", "e2e "+hex.EncodeToString(random(t, 12)), 100_000)
	vw.register(acct, nil)
	bearer := vw.passwordLogin(acct)
	userID := vw.get(bearer, "/api/accounts/profile")["id"].(string)
	apiKey := vw.post(bearer, "/api/accounts/api-key", map[string]any{"masterPasswordHash": acct.passwordHash()})["apiKey"].(string)
	org := newOrganisation(t)
	orgID := vw.post(bearer, "/api/organizations", map[string]any{
		"name": "Household " + suffix, "billingEmail": acct.email, "planType": 0,
		"collectionName": org.seal("Default collection"),
		"key":            org.keyFor(acct),
		"keys":           map[string]any{"publicKey": publicKeyB64(t, &org.priv.PublicKey), "encryptedPrivateKey": wrapPrivate(t, org.key, org.priv)},
	})["id"].(string)
	coll := vw.post(bearer, "/api/organizations/"+orgID+"/collections", map[string]any{
		"name": org.seal("nocturn"), "groups": []any{}, "users": []any{},
	})["id"].(string)
	c := item{typ: 1, name: "Router API", username: "admin", password: "router-e2e-password",
		uris: []uri{{api.URL + "/", nil}}}.cipher(t, org.key)
	c["organizationId"] = orgID
	routerID := vw.post(bearer, "/api/ciphers/create", map[string]any{"cipher": c, "collectionIds": []string{coll}})["id"].(string)

	// The workspace, with the source configured as `nocturn secret source add` does it.
	dir := t.TempDir()
	master, err := secret.DeriveMaster("e2e-passphrase", []byte("0123456789abcdef"), secret.WithWorkFactor(10))
	if err != nil {
		t.Fatal(err)
	}
	vault, err := workspace.OpenVault(master, dir, "e2e")
	if err != nil {
		t.Fatal(err)
	}
	src := workspace.SecretSource{Name: "bitwarden", Type: "bitwarden", Settings: map[string]string{"url": vw.base, "collection": "nocturn"}}
	creds := workspace.SourceCredentials{"client_id": "user." + userID, "client_secret": apiKey, "email": acct.email, "master_password": acct.password}
	if err := workspace.AddSecretSource(dir, vault, src, creds, workspace.AddSource); err != nil {
		t.Fatal(err)
	}
	llm := &scriptLLM{}
	appr := &yes{}
	w, err := workspace.Open(workspace.Host{LLM: llm, Master: master, Approver: appr, Log: slog.New(slog.DiscardHandler)}, "e2e", dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.Close)
	w.SyncSecrets(t.Context())
	if list, err := w.SecretSources(); err != nil || len(list) != 1 || list[0].State != workspace.SourceConnected {
		t.Fatalf("the sources are %+v, %v", list, err)
	}

	turn := func(tool, args string) string {
		t.Helper()
		llm.set(tool, args)
		id := chat.NewID()
		w.Chats().User().Submit(id, agentkit.Input{Text: "go"})
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			msgs, _ := w.Chats().User().Transcript(id)
			if n := len(msgs); n >= 2 && msgs[n-1].Role == agentkit.RoleAssistant && len(msgs[n-1].ToolCalls) == 0 {
				return msgs[len(msgs)-1].Content
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("the turn never finished")
		return ""
	}

	// The model sees the alias, the type and the host; never the username or the password.
	list := turn("secret_list", `{}`)
	if !strings.Contains(list, `"alias":"router-api"`) || !strings.Contains(list, `"type":"login"`) ||
		strings.Contains(list, "admin") || strings.Contains(list, "router-e2e-password") {
		t.Fatalf("secret_list: %s", list)
	}

	out := turn("http_read", `{"url":"`+api.URL+`/status","as":"router-api"}`)
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("admin:router-e2e-password"))
	if got := authSeen(); len(got) != 1 || got[0] != want {
		t.Fatalf("the service saw %q, want the item's Basic credentials", got)
	}
	if strings.Contains(out, want[len("Basic "):]) || strings.Contains(out, "router-e2e-password") {
		t.Fatalf("the echo reached the model: %s", out)
	}
	if !appr.asked(gate.Action{Kind: secret.UseKind, Target: "router-api@" + strings.TrimPrefix(api.URL, "http://")}) {
		t.Fatalf("the chat was not asked for the secret: %+v", appr.all())
	}

	// Another host is not a destination of the item: refused before anything is sent.
	other := strings.Replace(api.URL, "127.0.0.1", "localhost", 1)
	if out := turn("http_read", `{"url":"`+other+`/status","as":"router-api"}`); !strings.Contains(out, "not a destination") {
		t.Fatalf("another host: %s", out)
	}
	if got := authSeen(); len(got) != 1 {
		t.Fatalf("a request went out for a host the item does not name: %q", got)
	}

	// A remote device that may read every host still cannot use a secret nobody gave it.
	rules := []map[string]any{
		{"node": "builtin/http_read", "target": "*", "holder": "remote:laptop", "cell": "allow", "source": "owner"},
	}
	writePermissions(t, dir, rules, w)
	if _, err := w.CallRemote(t.Context(), "laptop", "http_read", `{"url":"`+api.URL+`/status","as":"router-api"}`); err == nil {
		t.Fatal("a remote device without a rule used the secret")
	}
	if got := authSeen(); len(got) != 1 {
		t.Fatalf("the remote device's request carried the secret: %q", got)
	}

	// The item taken out of the collection: its node and every rule on it are gone.
	appr.always()
	turn("http_read", `{"url":"`+api.URL+`/status","as":"router-api"}`)
	if !hasRule(t, dir, "secret/router-api") {
		t.Fatal("the answer \"always\" stored no rule on the secret")
	}
	time.Sleep(5 * time.Millisecond) // the revision date has millisecond resolution
	vw.do(http.MethodDelete, "/api/ciphers/"+routerID, bearer, "", nil)
	w.SyncSecrets(t.Context())
	if hasRule(t, dir, "secret/router-api") {
		t.Fatal("the removed item's rule stayed")
	}
	if list := turn("secret_list", `{}`); strings.Contains(list, "router-api") {
		t.Fatalf("the removed item is still listed: %s", list)
	}
}

// writePermissions adds rules to the workspace's permissions.json and reloads, as the owner editing
// the tree beside the daemon does.
func writePermissions(t *testing.T, dir string, add []map[string]any, w *workspace.Workspace) {
	t.Helper()
	path := filepath.Join(dir, "permissions.json")
	file := map[string]any{"version": 1, "rules": []any{}}
	if data, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(data, &file); err != nil {
			t.Fatal(err)
		}
	}
	rules, _ := file["rules"].([]any)
	for _, r := range add {
		rules = append(rules, r)
	}
	file["rules"] = rules
	data, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := w.Reload(); err != nil {
		t.Fatal(err)
	}
}

func hasRule(t *testing.T, dir, node string) bool {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "permissions.json"))
	if err != nil {
		return false
	}
	var file struct {
		Rules []struct {
			Node string `json:"node"`
		} `json:"rules"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	for _, r := range file.Rules {
		if r.Node == node {
			return true
		}
	}
	return false
}

// scriptLLM calls the tool it was last set to, then answers with what the tool returned (or its
// error).
type scriptLLM struct {
	mu         sync.Mutex
	tool, args string
}

func (l *scriptLLM) set(tool, args string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.tool, l.args = tool, args
}

func (l *scriptLLM) Next(_ context.Context, conv []agentkit.Message, _ []agentkit.ToolSpec) (agentkit.Step, error) {
	if n := len(conv); n > 0 && conv[n-1].Role == agentkit.RoleTool {
		return agentkit.Step{Answer: conv[n-1].Content}, nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return agentkit.Step{ToolCalls: []agentkit.ToolCall{{ID: "c1", Tool: l.tool, Args: l.args}}}, nil
}

// yes is the person at the phone: approves everything, remembering it once told to.
type yes struct {
	mu       sync.Mutex
	actions  []gate.Action
	remember bool
}

func (y *yes) Ask(_ context.Context, a gate.Action, ceiling gate.Recall, _ []gate.Grant) (bool, gate.Grant, gate.Recall, error) {
	y.mu.Lock()
	defer y.mu.Unlock()
	y.actions = append(y.actions, gate.Action{Kind: a.Kind, Target: a.Target})
	if y.remember && a.Kind == secret.UseKind {
		return true, gate.Grant{Kind: a.Kind, Target: a.Target}, ceiling, nil
	}
	return true, gate.Grant{}, gate.RecallNever, nil
}

func (y *yes) always() {
	y.mu.Lock()
	defer y.mu.Unlock()
	y.remember = true
}

func (y *yes) asked(a gate.Action) bool {
	y.mu.Lock()
	defer y.mu.Unlock()
	return slices.Contains(y.actions, a)
}

func (y *yes) all() []gate.Action {
	y.mu.Lock()
	defer y.mu.Unlock()
	return append([]gate.Action(nil), y.actions...)
}
