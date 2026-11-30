package serve

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/internal/auth"
	"github.com/efuturetoday/nocturn/internal/mcp"
	"github.com/efuturetoday/nocturn/internal/view"
	gossh "golang.org/x/crypto/ssh"
)

// The value the tests type. Finding it anywhere but in the encrypted vault is a leak.
const typedValue = "typed-token-on-the-wire-7f3a"

// awaitMsg waits for the next message on c that is a T satisfying done, keeping every message it passes.
func awaitMsg[T any](t *testing.T, c *conn, seen *[]any, done func(T) bool) T {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case m := <-c.control:
			*seen = append(*seen, m)
			if v, ok := m.(T); ok && done(v) {
				return v
			}
		case <-deadline:
			var zero T
			t.Fatalf("no such %T arrived; seen %+v", zero, *seen)
		}
	}
}

func anyOf[T any](T) bool { return true }

func isVaultAcme(c view.SecretChoice) bool { return c.Alias == "vault/acme" }

// An MCP server is given its token from the app: over the LAN only by choosing a secret, never by
// typing one; on a private connection by making a vault entry for its host, which it then connects
// with. A secret made for another host is refused, and the value is in no reply, broadcast, log line
// or file but the encrypted vault.
func TestSecret_ServerGetsItsCredential(t *testing.T) {
	owner, other, root, logs := sourceConns(t)
	var seen, seenOther []any

	owner.run(t, map[string]any{"cmd": "mcp.add", "ws": "main", "name": "acme", "url": "https://mcp.acme.example/mcp", "auth": "token"})

	other.run(t, map[string]any{"cmd": "secret.list", "ws": "main"})
	if l := awaitMsg(t, other, &seenOther, anyOf[SecretList]); l.Private || slices.ContainsFunc(l.Items, isVaultAcme) {
		t.Fatalf("the LAN's list = %+v", l)
	}
	other.run(t, map[string]any{"cmd": "secret.create", "ws": "main", "name": "acme", "value": typedValue, "hosts": []string{"mcp.acme.example"}, "bind": "acme"})
	if e := awaitMsg(t, other, &seenOther, func(e ErrorEvent) bool { return strings.HasPrefix(e.Text, "secret.create:") }); !strings.Contains(e.Text, "neither encrypted") {
		t.Fatalf("a value over the LAN: %s", e.Text)
	}
	other.run(t, map[string]any{"cmd": "plugin.configure", "ws": "main", "plugin": "any", "secrets": map[string]string{"key": typedValue}})
	if e := awaitMsg(t, other, &seenOther, func(e ErrorEvent) bool { return strings.HasPrefix(e.Text, "plugin.configure:") }); !strings.Contains(e.Text, "neither encrypted") {
		t.Fatalf("a plugin's credential over the LAN: %s", e.Text)
	}
	if _, err := os.Stat(filepath.Join(root, "main", "secrets.json")); err == nil {
		t.Fatal("a refused create wrote the secrets' configuration")
	}

	owner.run(t, map[string]any{"cmd": "secret.create", "ws": "main", "name": "acme", "value": typedValue, "hosts": []string{"mcp.acme.example"}, "bind": "acme"})
	if c := awaitMsg(t, owner, &seen, anyOf[SecretCreated]); c.Alias != "vault/acme" {
		t.Fatalf("created %+v", c)
	}
	if l := awaitMsg(t, other, &seenOther, anyOf[SecretList]); l.Private ||
		!slices.ContainsFunc(l.Items, func(c view.SecretChoice) bool {
			return isVaultAcme(c) && c.Source == "vault" && slices.Equal(c.Destinations, []string{"mcp.acme.example"})
		}) {
		t.Fatalf("the list after the create = %+v", l)
	}
	if b := awaitMsg(t, owner, &seen, anyOf[SecretBound]); b.Consumer != "acme" || b.Alias != "vault/acme" {
		t.Fatalf("bound %+v", b)
	}
	srv, err := mcp.Read(filepath.Join(root, "main", "extensions"), "acme")
	if err != nil || srv.Secret != "vault/acme" || srv.Auth != "" {
		t.Fatalf("mcp.json = %+v, %v", srv, err)
	}
	perms, err := os.ReadFile(filepath.Join(root, "main", "permissions.json"))
	if err != nil || !strings.Contains(string(perms), `"secret/vault/acme"`) || !strings.Contains(string(perms), `"ext:acme"`) {
		t.Fatalf("permissions.json: %s, %v", perms, err)
	}
	if l := awaitMsg(t, owner, &seen, func(l MCPList) bool {
		return len(l.Items) == 1 && l.Items[0].Secret == "vault/acme" && l.Items[0].State != "connecting"
	}); l.Items[0].Secret != "vault/acme" || l.Items[0].NeedsCredential {
		t.Fatalf("the server after the reload: %+v", l.Items[0])
	}

	// A secret made for another host is no credential for this server.
	owner.run(t, map[string]any{"cmd": "secret.create", "ws": "main", "name": "elsewhere", "value": "another-value", "hosts": []string{"api.other.example"}})
	awaitMsg(t, owner, &seen, anyOf[SecretCreated])
	other.run(t, map[string]any{"cmd": "secret.bind", "ws": "main", "consumer": "acme", "alias": "vault/elsewhere"})
	if e := awaitMsg(t, other, &seenOther, func(e ErrorEvent) bool { return strings.HasPrefix(e.Text, "secret.bind:") }); !strings.Contains(e.Text, "may go to api.other.example, not to mcp.acme.example") {
		t.Fatalf("a secret for another host: %s", e.Text)
	}

	for _, m := range append(seen, seenOther...) {
		data, _ := json.Marshal(m)
		if strings.Contains(string(data), typedValue) {
			t.Fatalf("a message carried the value: %s", data)
		}
	}
	if strings.Contains(logs.String(), typedValue) {
		t.Fatal("a log line carried the value")
	}
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, _ error) error {
		if d == nil || d.IsDir() {
			return nil
		}
		if data, _ := os.ReadFile(path); strings.Contains(string(data), typedValue) {
			t.Errorf("%s holds the value in clear", path)
		}
		return nil
	})
}

// Choosing and making secrets is the owner's: a device that may not manage gets nothing of it.
func TestSecret_TakesManage(t *testing.T) {
	owner, _, _, _ := sourceConns(t)
	owner.can = capabilitiesOf(auth.ClassAppliance)
	owner.can.chat = true
	var seen []any
	for _, cmd := range []string{"secret.list", "secret.bind", "secret.create"} {
		owner.run(t, map[string]any{"cmd": cmd, "ws": "main", "consumer": "acme", "alias": "vault/x", "name": "x", "value": "v", "hosts": []string{"h.example"}})
		if e := awaitMsg(t, owner, &seen, anyOf[ErrorEvent]); !strings.Contains(e.Text, "may not manage") {
			t.Fatalf("%s without manage: %s", cmd, e.Text)
		}
	}
	if len(seen) != 3 {
		t.Fatal(fmt.Sprint("more than the refusals: ", seen))
	}
}

// An OAuth client's secret is a value too: off a private connection mcp.add is refused before anything
// is written, and on one it is kept in the server's shard, not in mcp.json.
func TestSecret_MCPClientSecret(t *testing.T) {
	owner, other, root, logs := sourceConns(t)
	var seen []any
	add := map[string]any{"cmd": "mcp.add", "ws": "main", "name": "crm", "url": "https://crm.example/mcp", "oauth": map[string]any{
		"auth_url": "https://crm.example/authorize", "token_url": "https://crm.example/token",
		"client_id": "nocturn", "client_secret": typedValue, "scopes": []string{"read"},
	}}
	other.run(t, add)
	if e := awaitMsg(t, other, &seen, anyOf[ErrorEvent]); !strings.Contains(e.Text, "neither encrypted") {
		t.Fatalf("a client secret over the LAN: %s", e.Text)
	}
	if _, err := os.Stat(filepath.Join(root, "main", "extensions", "crm")); err == nil {
		t.Fatal("a refused add declared the server")
	}
	owner.run(t, add)
	awaitMsg(t, owner, &seen, func(l MCPList) bool { return len(l.Items) == 1 && l.Items[0].State != "connecting" })
	raw, err := os.ReadFile(filepath.Join(root, "main", "extensions", "crm", mcp.ConfigFile))
	if err != nil || strings.Contains(string(raw), typedValue) {
		t.Fatalf("mcp.json: %s, %v", raw, err)
	}
	if strings.Contains(logs.String(), typedValue) {
		t.Fatal("a log line carried the client secret")
	}
}

// An SSH key is made from the app as `nocturn secret set vault/<n> --ssh-user` makes one: over a
// private connection only, logging in as its user at its hosts, and given to no consumer.
func TestSecret_CreatesAnSSHKey(t *testing.T) {
	owner, other, _, _ := sourceConns(t)
	var seen, seenOther []any
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := gossh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatal(err)
	}
	key := string(pem.EncodeToMemory(block))
	cmd := map[string]any{"cmd": "secret.create", "ws": "main", "name": "nas-admin", "value": key, "hosts": []string{"nas.home.example"}, "sshUser": "admin"}

	other.run(t, cmd)
	if e := awaitMsg(t, other, &seenOther, func(e ErrorEvent) bool { return strings.HasPrefix(e.Text, "secret.create:") }); !strings.Contains(e.Text, "neither encrypted") {
		t.Fatalf("a key over the LAN: %s", e.Text)
	}
	bound := maps.Clone(cmd)
	bound["bind"] = "acme"
	owner.run(t, bound)
	if e := awaitMsg(t, owner, &seen, func(e ErrorEvent) bool { return strings.HasPrefix(e.Text, "secret.create:") }); !strings.Contains(e.Text, "no consumer") {
		t.Fatalf("a key given to a consumer: %s", e.Text)
	}
	owner.run(t, cmd)
	awaitMsg(t, owner, &seen, func(m SecretCreated) bool { return m.Alias == "vault/nas-admin" })
	owner.run(t, map[string]any{"cmd": "sshhost.list", "ws": "main"})
	l := awaitMsg(t, owner, &seen, anyOf[SSHHostList])
	if len(l.Keys) != 1 || l.Keys[0].Alias != "vault/nas-admin" || l.Keys[0].Source != "vault" ||
		!slices.Equal(l.Keys[0].Logins, []string{"admin@nas.home.example"}) {
		t.Fatalf("the SSH page lists %+v", l.Keys)
	}
}
