package serve

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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

	"github.com/efuturetoday/nocturn/internal/auth"
	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/view"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// lockedBuffer is a log sink the test reads while connections and the workspace write to it.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// The credentials the tests send. Each is distinctive, so finding one anywhere is a leak.
var wireCreds = map[string]any{
	"client_id": "user.4a7e-client-id-on-the-wire", "client_secret": "w1reClientSecret",
	"email": "Owner@Vault.Example", "master_password": "master password on the wire",
}

func credValues() []string {
	return []string{
		"user.4a7e-client-id-on-the-wire", "w1reClientSecret", "Owner@Vault.Example", "owner@vault.example",
		"Owner%40Vault.Example", "master password on the wire",
	}
}

// fakeVaultwarden answers a prelogin and refuses the API key with a message that quotes everything
// it was sent, as a careless server might.
func fakeVaultwarden(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		switch {
		case strings.HasSuffix(r.URL.Path, "/identity/accounts/prelogin/password"):
			_ = json.NewEncoder(w).Encode(map[string]any{"kdf": 0, "kdfIterations": 5000})
		case strings.HasSuffix(r.URL.Path, "/identity/connect/token"):
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"error": "invalid_client",
				"error_description": fmt.Sprintf("client %s with secret %s is unknown",
					r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")),
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// sourceConns is a daemon with a vault and two devices that may manage: owner on a private connection
// and other on one across the LAN. Everything either is sent, and every log line, is kept.
func sourceConns(t *testing.T) (owner, other *conn, root string, logs *lockedBuffer) {
	t.Helper()
	root = t.TempDir()
	master, err := secret.DeriveMaster("pw", []byte("salt-16-bytes-!!"), secret.WithWorkFactor(10))
	if err != nil {
		t.Fatal(err)
	}
	logs = &lockedBuffer{}
	log := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	reg, err := workspace.NewRegistry(workspace.Host{LLM: fakeLLM{}, Master: master, Log: log}, root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reg.Close)
	owner = connWith(reg)
	owner.can, owner.private, owner.log = capabilitiesOf(auth.ClassApp), true, log
	other = connWith(reg)
	other.hub = owner.hub
	other.can, other.log = capabilitiesOf(auth.ClassApp), log
	owner.hub.add(owner)
	owner.hub.add(other)
	return owner, other, root, logs
}

// sourceList waits for the next list on c that satisfies done, keeping every message it passes in seen.
func sourceList(t *testing.T, c *conn, seen *[]any, done func(SecretSourceList) bool) SecretSourceList {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case m := <-c.control:
			*seen = append(*seen, m)
			if l, ok := m.(SecretSourceList); ok && done(l) {
				return l
			}
		case <-deadline:
			t.Fatalf("no such secretsource.list arrived; seen %+v", *seen)
		}
	}
}

// The owner adds a Vaultwarden source over a private connection; the server refuses its API key while
// quoting it. Every device that may manage hears the source rejected, told whether its own
// connection could add one, and no reply, broadcast, error, log line or file names a credential.
func TestSecretSource_AddSyncRemove_NeverShowsTheCredentials(t *testing.T) {
	owner, other, root, logs := sourceConns(t)
	vw := fakeVaultwarden(t)
	var seen []any

	owner.run(t, map[string]any{"cmd": "secretsource.list", "ws": "main"})
	if l := sourceList(t, owner, &seen, func(SecretSourceList) bool { return true }); len(l.Items) != 0 || !l.Private {
		t.Fatalf("first list = %+v", l)
	}

	owner.run(t, map[string]any{
		"cmd": "secretsource.add", "ws": "main", "sourceType": "bitwarden", "name": "vault-home",
		"settings": map[string]any{"url": vw.URL, "collection": "nocturn", "organization": "home"}, "sync": "10m", "credentials": wireCreds,
	})
	rejected := func(l SecretSourceList) bool {
		return len(l.Items) == 1 && l.Items[0].State == view.SecretSourceStateRejected
	}
	got := sourceList(t, owner, &seen, rejected)
	s := got.Items[0]
	if s.Name != "vault-home" || s.Settings["url"] != vw.URL || s.Settings["collection"] != "nocturn" || s.Settings["organization"] != "home" ||
		s.SyncSeconds != 600 || !s.Credentials || !strings.Contains(s.Reason, "[redacted]") || !got.Private {
		t.Fatalf("the owner sees %+v", got)
	}
	if l := sourceList(t, other, &seen, rejected); l.Private {
		t.Fatal("a connection across the LAN was told it may add a source")
	}

	owner.run(t, map[string]any{"cmd": "secretsource.sync", "ws": "main", "name": "vault-home"})
	sourceList(t, owner, &seen, rejected)
	owner.run(t, map[string]any{"cmd": "secretsource.sync", "ws": "main", "name": "nope"})
	if e := next[ErrorEvent](t, owner); !strings.Contains(e.Text, `no secret source "nope"`) {
		t.Fatalf("sync of an unknown source: %q", e.Text)
	}

	owner.run(t, map[string]any{"cmd": "secretsource.remove", "ws": "main", "name": "vault-home"})
	sourceList(t, owner, &seen, func(l SecretSourceList) bool { return len(l.Items) == 0 })
	sourceList(t, other, &seen, func(l SecretSourceList) bool { return len(l.Items) == 0 })

	wire, err := json.Marshal(seen)
	if err != nil {
		t.Fatal(err)
	}
	files := ""
	for _, name := range []string{"secrets.json", "secret-aliases.json", "permissions.json"} {
		data, _ := os.ReadFile(filepath.Join(root, "main", name)) // a file not written holds nothing
		files += string(data)
	}
	for _, v := range credValues() {
		for where, text := range map[string]string{"the wire": string(wire), "the log": logs.String(), "the files": files} {
			if strings.Contains(text, v) {
				t.Errorf("%q is in %s: %s", v, where, text)
			}
		}
	}
}

// Over a connection that is not private an add is refused before it is read, says why, and stores
// nothing; a device that may not manage gets nothing of the domain.
func TestSecretSource_AddRefusedOffAPrivateConnection(t *testing.T) {
	_, other, root, logs := sourceConns(t)
	other.run(t, map[string]any{
		"cmd": "secretsource.add", "ws": "main", "sourceType": "bitwarden", "name": "vault-home",
		"settings": map[string]any{"url": "https://vault.example", "collection": "nocturn"}, "credentials": wireCreds,
	})
	other.run(t, map[string]any{
		"cmd": "secretsource.add", "ws": "main", "sourceType": "bitwarden", "name": "vault-home", "replace": true,
		"settings": map[string]any{"url": "https://vault.example", "collection": "nocturn"}, "credentials": wireCreds,
	})
	e := next[ErrorEvent](t, other)
	if !strings.HasPrefix(e.Text, "secretsource.add: refused: this connection is neither encrypted") {
		t.Fatalf("refusal = %q", e.Text)
	}
	if r := next[ErrorEvent](t, other); r.Text != e.Text {
		t.Fatalf("a replace's refusal = %q", r.Text)
	}
	if data, _ := os.ReadFile(filepath.Join(root, "main", "secrets.json")); len(data) != 0 {
		t.Fatalf("configured anyway: %s", data)
	}
	for _, v := range credValues() {
		if strings.Contains(e.Text+logs.String(), v) {
			t.Errorf("%q shows in the refusal or the log", v)
		}
	}

	other.can = capabilities{chat: true}
	other.run(t, map[string]any{"cmd": "secretsource.list", "ws": "main"})
	recvError(t, other, "may not manage the secret sources")
	other.can = capabilitiesOf(auth.ClassAppliance)
	other.run(t, map[string]any{"cmd": "secretsource.list", "ws": "main"})
	recvError(t, other, "may not use secretsource")
}

// A failed add says why in the daemon's words, never in the credentials it was handed.
func TestSecretSource_AddErrorsAreScrubbed(t *testing.T) {
	owner, _, _, logs := sourceConns(t)
	owner.run(t, map[string]any{
		"cmd": "secretsource.add", "ws": "main", "sourceType": "bitwarden", "name": "vault-home",
		"settings": map[string]any{"url": "http://vault.example", "collection": "nocturn"}, "credentials": wireCreds,
	})
	e := next[ErrorEvent](t, owner)
	if !strings.Contains(e.Text, "plain http only to a loopback host") {
		t.Fatalf("error = %q", e.Text)
	}
	// A sync interval that does not parse is quoted; the password next to it is not.
	owner.run(t, map[string]any{
		"cmd": "secretsource.add", "ws": "main", "sourceType": "bitwarden", "name": "vault-home",
		"settings": map[string]any{"url": "https://vault.example", "collection": "nocturn"}, "sync": "master password on the wire", "credentials": wireCreds,
	})
	e2 := next[ErrorEvent](t, owner)
	if !strings.Contains(e2.Text, "[redacted]") {
		t.Fatalf("error = %q", e2.Text)
	}
	for _, v := range credValues() {
		if strings.Contains(e.Text+e2.Text+logs.String(), v) {
			t.Errorf("%q shows in an error or the log", v)
		}
	}
}

// Several sources live side by side, each by its name: an add under a taken name is refused (the
// credentials it carried not quoted), a replace changes that one source's settings, and removing one
// leaves the other listed.
func TestSecretSource_SeveralByName(t *testing.T) {
	owner, _, _, logs := sourceConns(t)
	vw := fakeVaultwarden(t)
	var seen []any
	add := func(name string, replace bool, collection string) {
		owner.run(t, map[string]any{
			"cmd": "secretsource.add", "ws": "main", "sourceType": "bitwarden", "name": name, "replace": replace,
			"settings": map[string]any{"url": vw.URL, "collection": collection}, "credentials": wireCreds,
		})
	}
	names := func(l SecretSourceList) []string {
		var out []string
		for _, s := range l.Items {
			out = append(out, s.Name+"/"+s.Settings["collection"])
		}
		return out
	}
	// has waits for the sources named, each synced since it was added: the sync an add starts runs on
	// past the command, and the fake server refuses every key, so a synced source is rejected.
	has := func(want ...string) func(SecretSourceList) bool {
		return func(l SecretSourceList) bool {
			return slices.Equal(names(l), want) && !slices.ContainsFunc(l.Items, func(s view.SecretSource) bool {
				return s.State != view.SecretSourceStateRejected || s.Syncing
			})
		}
	}

	add("vault-home", false, "home")
	sourceList(t, owner, &seen, has("vault-home/home"))
	add("vault-office", false, "ops")
	sourceList(t, owner, &seen, has("vault-home/home", "vault-office/ops"))

	add("vault-home", false, "other")
	e := next[ErrorEvent](t, owner)
	if !strings.Contains(e.Text, `a source named "vault-home" is configured already`) {
		t.Fatalf("an add under a taken name: %q", e.Text)
	}
	add("vault-garden", true, "home")
	if e := next[ErrorEvent](t, owner); !strings.Contains(e.Text, `no secret source "vault-garden" to replace`) {
		t.Fatalf("a replace of nothing: %q", e.Text)
	}
	add("Vault Home", false, "home")
	if e := next[ErrorEvent](t, owner); !strings.Contains(e.Text, `source name "Vault Home"`) {
		t.Fatalf("a name that is no name: %q", e.Text)
	}

	add("vault-home", true, "family")
	sourceList(t, owner, &seen, has("vault-home/family", "vault-office/ops"))
	owner.run(t, map[string]any{"cmd": "secretsource.remove", "ws": "main", "name": "vault-home"})
	sourceList(t, owner, &seen, func(l SecretSourceList) bool { return slices.Equal(names(l), []string{"vault-office/ops"}) })

	wire, err := json.Marshal(seen)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range credValues() {
		if strings.Contains(string(wire)+e.Text+logs.String(), v) {
			t.Errorf("%q shows on the wire, in an error or the log", v)
		}
	}
}

// An edit carries no credential, so a device that manages may make it over a connection that is not
// private: a rename and a new collection keep the source's credentials. A new server is refused, it
// needs them again, and nothing the add carried shows anywhere.
func TestSecretSource_EditWithoutCredentials(t *testing.T) {
	owner, other, root, logs := sourceConns(t)
	vw := fakeVaultwarden(t)
	var seen []any
	owner.run(t, map[string]any{
		"cmd": "secretsource.add", "ws": "main", "sourceType": "bitwarden", "name": "vault-home",
		"settings": map[string]any{"url": vw.URL, "collection": "nocturn"}, "credentials": wireCreds,
	})
	synced := func(name string) func(SecretSourceList) bool {
		return func(l SecretSourceList) bool {
			return len(l.Items) == 1 && l.Items[0].Name == name && l.Items[0].State == view.SecretSourceStateRejected && !l.Items[0].Syncing
		}
	}
	sourceList(t, other, &seen, synced("vault-home"))

	other.run(t, map[string]any{
		"cmd": "secretsource.update", "ws": "main", "name": "vault-home", "newName": "home", "settings": map[string]any{"collection": "family"},
		"sync": "15m",
	})
	got := sourceList(t, other, &seen, synced("home"))
	if s := got.Items[0]; s.Settings["collection"] != "family" || s.SyncSeconds != 900 || !s.Credentials || s.Settings["url"] != vw.URL {
		t.Fatalf("after the edit: %+v", s)
	}

	other.run(t, map[string]any{"cmd": "secretsource.update", "ws": "main", "name": "home", "settings": map[string]any{"url": "https://vault.elsewhere.example"}})
	if e := next[ErrorEvent](t, other); !strings.Contains(e.Text, "secretsource.update: a new server needs the credentials again") {
		t.Fatalf("a new server without credentials: %q", e.Text)
	}
	data, _ := os.ReadFile(filepath.Join(root, "main", "secrets.json"))
	if !strings.Contains(string(data), vw.URL) || strings.Contains(string(data), "elsewhere") {
		t.Fatalf("secrets.json after the refused edit: %s", data)
	}

	wire, err := json.Marshal(seen)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range credValues() {
		if strings.Contains(string(wire)+logs.String()+string(data), v) {
			t.Errorf("%q shows on the wire, in the log or the file", v)
		}
	}
}

func TestPrivateTransport(t *testing.T) {
	for _, tc := range []struct {
		name   string
		remote string
		header map[string]string
		want   bool
	}{
		{"this machine", "127.0.0.1:50000", nil, true},
		{"this machine over IPv6", "[::1]:50000", nil, true},
		{"a public address", "192.0.2.10:50000", nil, false},
		{"a public address claiming https", "192.0.2.10:50000", map[string]string{"X-Forwarded-Proto": "https"}, false},
		{"the home network", "192.168.2.40:50000", nil, true},
		{"a 10/8 network", "10.1.2.3:50000", nil, true},
		{"a 172.16/12 network", "172.20.0.9:50000", nil, true},
		{"just outside 172.16/12", "172.32.0.9:50000", nil, false},
		{"IPv4 link-local", "169.254.10.20:50000", nil, true},
		{"IPv6 unique local", "[fd12:3456::7]:50000", nil, true},
		{"IPv6 link-local", "[fe80::1%en0]:50000", nil, true},
		{"a public IPv6 address", "[2001:db8::1]:50000", nil, false},
		{"a home peer that forwards, claiming https", "192.168.2.40:50000", map[string]string{"X-Forwarded-Proto": "https"}, false},
		{"a home peer that forwards for another", "192.168.2.40:50000", map[string]string{"X-Forwarded-For": "203.0.113.5"}, false},
		{"a home peer that forwards by RFC 7239", "192.168.2.40:50000", map[string]string{"Forwarded": `for=203.0.113.5;proto=https`}, false},
		{"a proxy here that terminated TLS", "127.0.0.1:50000", map[string]string{"X-Forwarded-Proto": "https", "X-Forwarded-For": "192.0.2.10"}, true},
		{"a proxy here naming wss", "127.0.0.1:50000", map[string]string{"X-Forwarded-Proto": "wss"}, true},
		{"a proxy here by RFC 7239", "127.0.0.1:50000", map[string]string{"Forwarded": `for=192.0.2.10;proto=https`}, true},
		{"a proxy here over plain http", "127.0.0.1:50000", map[string]string{"X-Forwarded-Proto": "http"}, false},
		{"a proxy here that does not say", "127.0.0.1:50000", map[string]string{"X-Forwarded-For": "192.0.2.10"}, false},
		{"two hops, one plain", "127.0.0.1:50000", map[string]string{"X-Forwarded-Proto": "https, http"}, false},
		{"no address", "", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/ws", nil)
			r.RemoteAddr = tc.remote
			for k, v := range tc.header {
				r.Header.Set(k, v)
			}
			if got := privateTransport(r); got != tc.want {
				t.Fatalf("privateTransport = %v, want %v", got, tc.want)
			}
		})
	}
}

// The providers come with their two forms, the credentials' every field required: what the app draws
// an add from, naming no provider itself.
func TestSecretSource_ProvidersCarryTheirForms(t *testing.T) {
	_, other, _, _ := sourceConns(t)
	other.run(t, map[string]any{"cmd": "secretsource.providers"})
	got := next[SecretSourceProviders](t, other)
	if len(got.Items) == 0 || got.Items[0].Type != "bitwarden" || got.Items[0].Title != "Vaultwarden" {
		t.Fatalf("providers = %+v", got.Items)
	}
	p := got.Items[0]
	if _, ok := p.Settings.Properties["url"]; !ok || len(p.Credentials.Required) != 4 || len(p.Credentials.Properties) != 4 {
		t.Fatalf("bitwarden's forms = %+v / %+v", p.Settings, p.Credentials)
	}
	if !slices.Equal(p.Pinned, []string{"url"}) || !slices.Equal(p.NameFrom, []string{"url", "collection"}) {
		t.Fatalf("pinned %v, name from %v", p.Pinned, p.NameFrom)
	}
}
