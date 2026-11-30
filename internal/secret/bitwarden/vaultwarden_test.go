package bitwarden_test

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/secret/bitwarden"
)

// vaultwardenEnv names the server the end-to-end test runs against. Unset, the test is skipped, so
// a plain `go test ./...` needs no Docker.
const vaultwardenEnv = "NOCTURN_VAULTWARDEN_URL"

// TestVaultwarden runs the client against a real server, with an account, an organisation, its
// collections and items the test makes through the API, encrypted client-side as the web vault does:
//
//	docker run --rm -d --name vw-e2e -p 127.0.0.1:8080:80 -e LOGIN_RATELIMIT_MAX_BURST=100 vaultwarden/server:1.37.3
//	NOCTURN_VAULTWARDEN_URL=http://127.0.0.1:8080 go test ./internal/secret/bitwarden/ -run Vaultwarden -v
//
// Every run registers fresh accounts, so it can run again against the same server.
func TestVaultwarden(t *testing.T) {
	base := os.Getenv(vaultwardenEnv)
	if base == "" {
		t.Skipf("%s is not set: no Vaultwarden to test against (see the test's comment)", vaultwardenEnv)
	}
	vw := &vaultwarden{t: t, base: strings.TrimSuffix(base, "/"), http: &http.Client{Timeout: 30 * time.Second}}
	vw.waitAlive()

	suffix := hex.EncodeToString(random(t, 6))
	acct := newAccount(t, "nocturn-"+suffix+"@e2e.example", "e2e "+hex.EncodeToString(random(t, 12)), 100_000)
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
	collection := func(name string) string {
		return vw.post(bearer, "/api/organizations/"+orgID+"/collections", map[string]any{
			"name": org.seal(name), "groups": []any{}, "users": []any{},
		})["id"].(string)
	}
	nocturnColl, familyColl := collection("nocturn"), collection("family")

	create := func(it item, collections ...string) string {
		c := it.cipher(t, org.key)
		c["organizationId"] = orgID
		return vw.post(bearer, "/api/ciphers/create", map[string]any{"cipher": c, "collectionIds": collections})["id"].(string)
	}
	ssh := sshItem(t, "NAS deploy key")
	routerID := create(item{
		typ: 1, name: "Router", username: "admin", password: "router-pw", totp: "JBSWY3DPEHPK3PXP", ownKey: true,
		uris: []uri{{"https://router.home.example/admin", new(0)}, {"router.home.example:8443", nil}},
	}, nocturnColl)
	portainerID := create(item{
		typ: 2, name: "Portainer API",
		fields: []field{{"X-API-Key", "ptr_e2e_token", 1}},
	}, nocturnColl)
	sshID := create(ssh, nocturnColl, familyColl)
	create(item{typ: 1, name: "Family Netflix", username: "u", password: "p"}, familyColl)
	personal := item{typ: 1, name: "My own", username: "u", password: "p"}.cipher(t, acct.userKey)
	vw.post(bearer, "/api/ciphers", personal)

	cfg := bitwarden.Config{
		URL: vw.base, Email: strings.ToUpper(acct.email), ClientID: "user." + userID, ClientSecret: apiKey,
		MasterPassword: acct.password, Collection: "nocturn",
	}
	ctx := t.Context()
	c, err := bitwarden.Open(ctx, cfg)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(c.Lock)

	items, err := c.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]secret.Item{}
	for _, it := range items {
		got[it.Ref.Item] = it
	}
	if len(items) != 3 || got[routerID].Type != secret.ItemLogin || got[portainerID].Type != secret.ItemNote || got[sshID].Type != secret.ItemSSHKey {
		t.Fatalf("items %+v", items)
	}
	if want := []secret.Destination{{Scheme: "https", Host: "router.home.example"}, {Host: "router.home.example", Port: "8443"}}; !slices.Equal(got[routerID].Destinations, want) {
		t.Fatalf("router destinations %+v", got[routerID].Destinations)
	}
	if !slices.Equal(got[portainerID].Fields, []string{"X-API-Key"}) {
		t.Fatalf("portainer fields %v", got[portainerID].Fields)
	}
	if s := c.Skipped(); len(s) != 0 {
		t.Fatalf("skipped %+v", s)
	}

	m, err := c.Resolve(ctx, secret.Ref{Source: "bitwarden", Item: routerID})
	if err != nil {
		t.Fatal(err)
	}
	if l := m.(secret.Login); l.Username != "admin" || string(l.Password) != "router-pw" || string(l.TOTP) != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("router %#v", l)
	}
	if m, err = c.Resolve(ctx, secret.Ref{Source: "bitwarden", Item: portainerID, Field: "X-API-Key"}); err != nil || string(m.(secret.Token).Value) != "ptr_e2e_token" {
		t.Fatalf("portainer = %#v, %v", m, err)
	}
	if m, err = c.Resolve(ctx, secret.Ref{Source: "bitwarden", Item: sshID}); err != nil {
		t.Fatal(err)
	}
	if k := m.(secret.SSHKey); string(k.PrivateKey) != ssh.sshPrivate || k.PublicKey != ssh.sshPublic || k.Fingerprint != ssh.sshFP {
		t.Fatalf("ssh key %#v", k)
	}

	// The revision date is the change check: still, then moved by a new item in the collection.
	if changed, err := c.Refresh(ctx); err != nil || changed {
		t.Fatalf("Refresh before any change = %v, %v", changed, err)
	}
	time.Sleep(5 * time.Millisecond) // the revision date has millisecond resolution
	grafanaID := create(item{typ: 1, name: "Grafana", username: "g", password: "gpw"}, nocturnColl)
	if changed, err := c.Changed(ctx); err != nil || !changed {
		t.Fatalf("Changed after a new item = %v, %v", changed, err)
	}
	if changed, err := c.Refresh(ctx); err != nil || !changed {
		t.Fatalf("Refresh = %v, %v", changed, err)
	}
	if _, err := c.Resolve(ctx, secret.Ref{Source: "bitwarden", Item: grafanaID}); err != nil {
		t.Fatalf("new item after Refresh: %v", err)
	}

	for name, tt := range map[string]struct {
		mutate func(*bitwarden.Config)
		want   error
	}{
		"wrong master password": {func(c *bitwarden.Config) { c.MasterPassword += "x" }, bitwarden.ErrLocked},
		"wrong API key":         {func(c *bitwarden.Config) { c.ClientSecret += "x" }, bitwarden.ErrRejected},
		"no such collection":    {func(c *bitwarden.Config) { c.Collection = "nothing" }, bitwarden.ErrNotFound},
	} {
		bad := cfg
		tt.mutate(&bad)
		if _, err := bitwarden.Open(ctx, bad); !errors.Is(err, tt.want) {
			t.Fatalf("%s: err = %v, want %v", name, err, tt.want)
		}
	}

	// An Argon2id account unlocks too: it opens, then finds no collection, which only an open key
	// can tell.
	argon := newAccount(t, "nocturn-argon-"+suffix+"@e2e.example", "argon "+suffix, 100_000)
	argon.master = bitwarden.MasterKeyArgon2id(argon.password, argon.email, 3, 64, 4)
	vw.register(argon, map[string]any{"kdf": 1, "kdfIterations": 3, "kdfMemory": 64, "kdfParallelism": 4})
	argonBearer := vw.passwordLogin(argon)
	argonID := vw.get(argonBearer, "/api/accounts/profile")["id"].(string)
	argonKey := vw.post(argonBearer, "/api/accounts/api-key", map[string]any{"masterPasswordHash": argon.passwordHash()})["apiKey"].(string)
	argonCfg := bitwarden.Config{
		URL: vw.base, Email: argon.email, ClientID: "user." + argonID, ClientSecret: argonKey,
		MasterPassword: argon.password, Collection: "nocturn",
	}
	if _, err := bitwarden.Open(ctx, argonCfg); !errors.Is(err, bitwarden.ErrNotFound) {
		t.Fatalf("Argon2id account: err = %v, want ErrNotFound", err)
	}
	argonCfg.MasterPassword += "x"
	if _, err := bitwarden.Open(ctx, argonCfg); !errors.Is(err, bitwarden.ErrLocked) {
		t.Fatalf("Argon2id account, wrong password: err = %v, want ErrLocked", err)
	}
}

// vaultwarden is the test's own client for what nocturn never does: register, log in with a
// password, create an organisation and its items.
type vaultwarden struct {
	t    *testing.T
	base string
	http *http.Client
}

func (vw *vaultwarden) waitAlive() {
	deadline := time.Now().Add(60 * time.Second)
	for {
		resp, err := vw.http.Get(vw.base + "/alive")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		if time.Now().After(deadline) {
			vw.t.Fatalf("Vaultwarden at %s is not alive: %v", vw.base, err)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// register creates the account through /identity/accounts/register (the /api one went in 1.36).
func (vw *vaultwarden) register(a *account, kdf map[string]any) {
	body := map[string]any{
		"email": a.email, "name": "nocturn e2e",
		"masterPasswordHash": a.passwordHash(), "masterPasswordHint": nil,
		"key": a.wrappedUserKey(),
		"kdf": 0, "kdfIterations": a.iterations, "kdfMemory": nil, "kdfParallelism": nil,
		"keys": map[string]any{"publicKey": a.publicKey(vw.t), "encryptedPrivateKey": a.wrappedPrivateKey(vw.t)},
	}
	maps.Copy(body, kdf)
	vw.post("", "/identity/accounts/register", body)
}

func (vw *vaultwarden) passwordLogin(a *account) string {
	form := url.Values{
		"grant_type": {"password"}, "username": {a.email}, "password": {a.passwordHash()},
		"scope": {"api offline_access"}, "client_id": {"web"},
		"deviceType": {"9"}, "deviceIdentifier": {fmt.Sprintf("e2e-%x", random(vw.t, 8))}, "deviceName": {"nocturn e2e"},
	}
	out := vw.do(http.MethodPost, "/identity/connect/token", "", "application/x-www-form-urlencoded", []byte(form.Encode()))
	return out["access_token"].(string)
}

func (vw *vaultwarden) get(bearer, path string) map[string]any {
	return vw.do(http.MethodGet, path, bearer, "", nil)
}

func (vw *vaultwarden) post(bearer, path string, body any) map[string]any {
	b, err := json.Marshal(body)
	if err != nil {
		vw.t.Fatal(err)
	}
	return vw.do(http.MethodPost, path, bearer, "application/json", b)
}

func (vw *vaultwarden) do(method, path, bearer, contentType string, body []byte) map[string]any {
	vw.t.Helper()
	req, err := http.NewRequestWithContext(vw.t.Context(), method, vw.base+path, bytes.NewReader(body))
	if err != nil {
		vw.t.Fatal(err)
	}
	req.Header.Set("Bitwarden-Client-Version", "2025.12.0")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := vw.http.Do(req)
	if err != nil {
		vw.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode/100 != 2 {
		vw.t.Fatalf("%s %s: %s: %s", method, path, resp.Status, data)
	}
	out := map[string]any{}
	if len(bytes.TrimSpace(data)) > 0 {
		if err := json.Unmarshal(data, &out); err != nil {
			vw.t.Fatalf("%s %s: %v: %s", method, path, err, data)
		}
	}
	return out
}
