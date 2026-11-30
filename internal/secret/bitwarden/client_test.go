package bitwarden_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/secret/bitwarden"
)

// fakeServer answers the four endpoints the client calls, from a vault built with the fixture. It
// is reached through a RoundTripper, not a socket, so a synctest bubble can move its clock.
type fakeServer struct {
	t      *testing.T
	acct   *account
	org    *organisation
	orgID  string
	secret string // the API key's client secret
	expiry int    // expires_in of each token

	mu          sync.Mutex
	revision    int64
	ciphers     []map[string]any
	collections []map[string]any
	tokens      map[string]bool // live access tokens
	logins      int
	syncs       int
}

const (
	fakeClientID   = "user.11111111-2222-3333-4444-555555555555"
	fakeCollection = "c0ffee00-0000-0000-0000-000000000001"
	otherColl      = "c0ffee00-0000-0000-0000-000000000002"
)

func newFakeServer(t *testing.T) *fakeServer {
	t.Helper()
	f := &fakeServer{
		t:      t,
		acct:   newAccount(t, "nocturn@home.example", "a master password", 5000),
		org:    newOrganisation(t),
		orgID:  "0a000000-0000-0000-0000-000000000001",
		secret: "api-key-secret",
		expiry: 7200,
		tokens: make(map[string]bool),
	}
	f.revision = 1_700_000_000_000
	f.collections = []map[string]any{
		{"id": fakeCollection, "organizationId": f.orgID, "name": f.org.seal("nocturn")},
		{"id": otherColl, "organizationId": f.orgID, "name": f.org.seal("family")},
	}
	return f
}

// add puts an item into the vault, in the given collections; personal leaves the organisation out.
func (f *fakeServer) add(id string, it item, collections ...string) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := it.cipher(f.t, f.org.key)
	c["id"] = id
	c["organizationId"] = f.orgID
	c["collectionIds"] = collections
	c["deletedDate"] = nil
	f.ciphers = append(f.ciphers, c)
	f.revision++
	return c
}

func (f *fakeServer) client() *http.Client {
	return &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		f.ServeHTTP(rec, r)
		return rec.Result(), nil
	})}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (rt roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return rt(r) }

func (f *fakeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Bitwarden-Client-Version") == "" {
		http.Error(w, "no client version", http.StatusBadRequest)
		return
	}
	write := func(v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	switch r.Method + " " + r.URL.Path {
	case "POST /identity/connect/token":
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		form := r.PostForm
		if form.Get("grant_type") != "client_credentials" || form.Get("scope") != "api" ||
			form.Get("deviceIdentifier") != bitwarden.DeviceID(fakeClientID) || form.Get("deviceType") == "" || form.Get("deviceName") == "" {
			http.Error(w, `{"message":"bad login form"}`, http.StatusBadRequest)
			return
		}
		if form.Get("client_id") != fakeClientID || form.Get("client_secret") != f.secret {
			w.WriteHeader(http.StatusBadRequest)
			write(map[string]string{"error": "invalid_client", "message": "Incorrect client_secret"})
			return
		}
		f.logins++
		tok := "tok-" + strconv.Itoa(f.logins)
		f.tokens[tok] = true
		write(map[string]any{"access_token": tok, "expires_in": f.expiry, "token_type": "Bearer"})
	case "POST /identity/accounts/prelogin/password":
		write(map[string]any{"kdf": 0, "kdfIterations": f.acct.iterations, "kdfMemory": nil, "kdfParallelism": nil, "salt": nil})
	case "GET /api/accounts/revision-date":
		if f.authorized(w, r) {
			write(f.revision)
		}
	case "GET /api/sync":
		if !f.authorized(w, r) {
			return
		}
		f.syncs++
		write(map[string]any{
			"profile": map[string]any{
				"id": "11111111-2222-3333-4444-555555555555", "email": f.acct.email,
				"key": f.acct.wrappedUserKey(), "privateKey": f.acct.wrappedPrivateKey(f.t),
				"organizations": []map[string]any{{"id": f.orgID, "name": "Household", "key": f.org.keyFor(f.acct)}},
			},
			"collections": f.collections,
			"ciphers":     f.ciphers,
		})
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeServer) authorized(w http.ResponseWriter, r *http.Request) bool {
	tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || !f.tokens[tok] {
		w.WriteHeader(http.StatusUnauthorized)
		return false
	}
	return true
}

func (f *fakeServer) config() bitwarden.Config {
	return bitwarden.Config{
		URL: "https://vault.home.example", Email: "Nocturn@Home.example ", ClientID: fakeClientID,
		ClientSecret: f.secret, MasterPassword: f.acct.password, Collection: "nocturn",
	}
}

func (f *fakeServer) open(t *testing.T, mutate ...func(*bitwarden.Config)) (*bitwarden.Client, error) {
	t.Helper()
	cfg := f.config()
	for _, m := range mutate {
		m(&cfg)
	}
	return bitwarden.Open(t.Context(), cfg, bitwarden.WithHTTPClient(f.client()))
}

// household fills the fake vault with the cases the collection rule has to sort out.
func household(t *testing.T, f *fakeServer) {
	t.Helper()
	f.add("login-1", item{
		typ: 1, name: "Router", username: "admin", password: "router-pw", totp: "otpauth://totp/router?secret=JBSWY3DPEHPK3PXP",
		uris: []uri{
			{"https://router.home.example/admin", new(0)}, // base-domain match: still the exact host
			{"router.home.example:8443", nil},
			{`^https://.*\.home\.example$`, new(4)},
		},
		fields: []field{{"note", "visible text", 0}, {"remember me", "true", 2}},
	}, fakeCollection)
	f.add("note-1", item{
		typ: 2, name: "Portainer API", ownKey: true,
		fields: []field{{"X-API-Key", "ptr_abc123", 1}, {"dup", "a", 0}, {"dup", "b", 0}},
	}, fakeCollection)
	f.add("ssh-1", sshItem(t, "NAS"), fakeCollection, otherColl)
	f.add("other-1", item{typ: 1, name: "Family Netflix", username: "u", password: "p"}, otherColl)
	deleted := f.add("deleted-1", item{typ: 1, name: "Old", username: "u", password: "p"}, fakeCollection)
	deleted["deletedDate"] = "2026-01-01T00:00:00.000000Z"
	f.add("card-1", item{typ: 3, name: "Visa"}, fakeCollection)
	personal := f.add("personal-1", item{typ: 1, name: "Mine", username: "u", password: "p"})
	personal["organizationId"] = nil
	cose := f.add("cose-1", item{typ: 1, name: "placeholder"}, fakeCollection)
	cose["name"] = "7.oQEDBFAAAQIDBAUGBwgJCgsMDQ4P"
}

func TestOpen_ExposesTheCollectionOnly(t *testing.T) {
	f := newFakeServer(t)
	household(t, f)
	c, err := f.open(t)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	items, err := c.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, it := range items {
		names = append(names, it.Name+"/"+it.Type.String())
	}
	if want := []string{"NAS/ssh-key", "Portainer API/note", "Router/login"}; !slices.Equal(names, want) {
		t.Fatalf("items %v, want %v", names, want)
	}

	router := items[2]
	if router.Ref != (secret.Ref{Source: "bitwarden", Item: "login-1"}) {
		t.Fatalf("ref %+v", router.Ref)
	}
	wantDest := []secret.Destination{
		{Scheme: "https", Host: "router.home.example"},
		{Host: "router.home.example", Port: "8443"},
	}
	if !slices.Equal(router.Destinations, wantDest) {
		t.Fatalf("destinations %+v", router.Destinations)
	}
	if !slices.Equal(router.Fields, []string{"note"}) {
		t.Fatalf("fields %v (a boolean field is not offered)", router.Fields)
	}
	if !slices.Equal(items[1].Fields, []string{"X-API-Key", "dup"}) {
		t.Fatalf("note fields %v", items[1].Fields)
	}

	skipped := c.Skipped()
	if len(skipped) != 1 || skipped[0].ID != "cose-1" || !errors.Is(skipped[0].Err, bitwarden.ErrUnsupportedEncryption) {
		t.Fatalf("skipped %+v", skipped)
	}

	hits, err := c.Search(t.Context(), "router.home")
	if err != nil || len(hits) != 1 || hits[0].Name != "Router" {
		t.Fatalf("Search = %v, %v", hits, err)
	}
}

func TestResolve(t *testing.T) {
	f := newFakeServer(t)
	household(t, f)
	ssh := sshItem(t, "Deploy key")
	f.add("ssh-2", ssh, fakeCollection)
	c, err := f.open(t)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	resolve := func(s string) (secret.Material, error) {
		ref, err := secret.ParseRef(s)
		if err != nil {
			t.Fatal(err)
		}
		return c.Resolve(ctx, ref)
	}

	m, err := resolve("bitwarden:login-1")
	if err != nil {
		t.Fatal(err)
	}
	if l, ok := m.(secret.Login); !ok || l.Username != "admin" || string(l.Password) != "router-pw" || string(l.TOTP) != "otpauth://totp/router?secret=JBSWY3DPEHPK3PXP" {
		t.Fatalf("login %#v", m)
	}
	if m, err = resolve("bitwarden:note-1/X-API-Key"); err != nil || string(m.(secret.Token).Value) != "ptr_abc123" {
		t.Fatalf("field = %#v, %v", m, err)
	}
	if m, err = resolve("bitwarden:ssh-2"); err != nil {
		t.Fatal(err)
	}
	if k := m.(secret.SSHKey); string(k.PrivateKey) != ssh.sshPrivate || k.PublicKey != ssh.sshPublic || k.Fingerprint != ssh.sshFP {
		t.Fatalf("ssh key %#v", k)
	}

	for ref, want := range map[string]error{
		"bitwarden:note-1":              secret.ErrWrongMaterial,
		"bitwarden:note-1/missing":      bitwarden.ErrNotFound,
		"bitwarden:note-1/dup":          bitwarden.ErrNotFound, // two fields of one name: refused, not picked
		"bitwarden:login-1/remember me": bitwarden.ErrNotFound,
		"bitwarden:other-1":             bitwarden.ErrNotFound,
		"bitwarden:deleted-1":           bitwarden.ErrNotFound,
		"bitwarden:personal-1":          bitwarden.ErrNotFound,
		"bitwarden:card-1":              bitwarden.ErrNotFound,
		"bitwarden:cose-1":              bitwarden.ErrNotFound,
		"vault:login-1":                 bitwarden.ErrNotFound,
	} {
		if _, err := resolve(ref); !errors.Is(err, want) {
			t.Fatalf("%s: err = %v, want %v", ref, err, want)
		}
	}
}

// Material from the collection rides the injector exactly as a vault entry does.
func TestSourceResolver_InjectsFromTheCollection(t *testing.T) {
	f := newFakeServer(t)
	household(t, f)
	c, err := f.open(t)
	if err != nil {
		t.Fatal(err)
	}
	in := secret.NewInjector(secret.NewStore(),
		secret.Binding{Secret: "portainer", Host: "portainer.home.example", Header: "X-API-Key"},
		secret.Binding{Secret: "router", Host: "router.home.example", Header: "Authorization", Prefix: "Basic "},
	)
	in.SetResolver("portainer", secret.SourceResolver(c, secret.Ref{Source: "bitwarden", Item: "note-1", Field: "X-API-Key"}))
	in.SetResolver("router", secret.SourceResolver(c, secret.Ref{Source: "bitwarden", Item: "login-1"}))

	req := &secret.Request{}
	if _, err := in.InjectMatching(t.Context(), req, "portainer.home.example"); err != nil {
		t.Fatal(err)
	}
	if req.Headers["X-API-Key"] != "ptr_abc123" {
		t.Fatalf("headers %v", req.Headers)
	}
	req = &secret.Request{}
	if _, err := in.InjectMatching(t.Context(), req, "router.home.example"); err != nil {
		t.Fatal(err)
	}
	if want := "Basic " + base64.StdEncoding.EncodeToString([]byte("admin:router-pw")); req.Headers["Authorization"] != want {
		t.Fatalf("headers %v", req.Headers)
	}
}

func TestOpen_Refusals(t *testing.T) {
	f := newFakeServer(t)
	household(t, f)
	tests := []struct {
		name   string
		mutate func(*bitwarden.Config)
		want   error
	}{
		{"wrong master password", func(c *bitwarden.Config) { c.MasterPassword = "not it" }, bitwarden.ErrLocked},
		{"wrong API key", func(c *bitwarden.Config) { c.ClientSecret = "nope" }, bitwarden.ErrRejected},
		{"another account's email", func(c *bitwarden.Config) { c.Email = "someone@else.example" }, bitwarden.ErrRejected},
		{"no such collection", func(c *bitwarden.Config) { c.Collection = "nothing" }, bitwarden.ErrNotFound},
		{"collection in another organisation", func(c *bitwarden.Config) { c.Organization = "Work" }, bitwarden.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := f.open(t, tt.mutate); !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
		})
	}
	for _, sel := range []func(*bitwarden.Config){
		func(c *bitwarden.Config) { c.Collection = fakeCollection },
		func(c *bitwarden.Config) { c.Organization = "Household" },
		func(c *bitwarden.Config) { c.Organization = f.orgID },
	} {
		if _, err := f.open(t, sel); err != nil {
			t.Fatalf("selecting by id or organisation: %v", err)
		}
	}
	if _, err := f.open(t, func(c *bitwarden.Config) { c.URL = "http://vault.home.example" }); err == nil {
		t.Fatal("plain http to a remote host accepted")
	}
}

func TestRefresh_SyncsOnlyWhenTheRevisionMoved(t *testing.T) {
	f := newFakeServer(t)
	household(t, f)
	c, err := f.open(t)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if changed, err := c.Refresh(ctx); err != nil || changed {
		t.Fatalf("Refresh = %v, %v; want no change", changed, err)
	}
	if f.syncs != 1 {
		t.Fatalf("%d syncs, want 1", f.syncs)
	}
	f.add("login-2", item{typ: 1, name: "Grafana", username: "u", password: "p", uris: []uri{{"https://grafana.home.example", nil}}}, fakeCollection)
	if changed, err := c.Changed(ctx); err != nil || !changed {
		t.Fatalf("Changed = %v, %v", changed, err)
	}
	if changed, err := c.Refresh(ctx); err != nil || !changed {
		t.Fatalf("Refresh = %v, %v", changed, err)
	}
	if hits, _ := c.Search(ctx, "grafana"); len(hits) != 1 {
		t.Fatalf("new item not found: %v", hits)
	}
	if changed, _ := c.Changed(ctx); changed {
		t.Fatal("changed right after a refresh")
	}
}

// A token is replaced before it expires, and once more when the server stops accepting it.
func TestToken_RenewedOnExpiryAndOnRefusal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFakeServer(t)
		f.expiry = 3600
		household(t, f)
		c, err := bitwarden.Open(context.Background(), f.config(), bitwarden.WithHTTPClient(f.client()))
		if err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		if _, err := c.Changed(ctx); err != nil || f.logins != 1 {
			t.Fatalf("Changed: %v, %d logins", err, f.logins)
		}
		time.Sleep(59*time.Minute + 30*time.Second) // inside the minute before expiry
		if _, err := c.Changed(ctx); err != nil || f.logins != 2 {
			t.Fatalf("near expiry: %v, %d logins, want 2", err, f.logins)
		}
		f.mu.Lock()
		clear(f.tokens) // the server forgets every token
		f.mu.Unlock()
		if _, err := c.Changed(ctx); err != nil || f.logins != 3 {
			t.Fatalf("after a 401: %v, %d logins, want 3", err, f.logins)
		}
	})
}

func TestLock(t *testing.T) {
	f := newFakeServer(t)
	household(t, f)
	c, err := f.open(t)
	if err != nil {
		t.Fatal(err)
	}
	c.Lock()
	ctx := t.Context()
	if _, err := c.List(ctx); !errors.Is(err, bitwarden.ErrLocked) {
		t.Fatalf("List: %v", err)
	}
	if _, err := c.Resolve(ctx, secret.Ref{Source: "bitwarden", Item: "login-1"}); !errors.Is(err, bitwarden.ErrLocked) {
		t.Fatalf("Resolve: %v", err)
	}
	if _, err := c.Refresh(ctx); !errors.Is(err, bitwarden.ErrLocked) {
		t.Fatalf("Refresh: %v", err)
	}
	if f.logins != 1 {
		t.Fatalf("a locked client logged in: %d logins", f.logins)
	}
}

// A redirect is not followed: the login's body is the client secret, and a 307 would carry it on.
func TestOpen_FollowsNoRedirect(t *testing.T) {
	var elsewhere bool
	hc := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		if r.URL.Host == "vault.home.example" {
			http.Redirect(rec, r, "https://elsewhere.example"+r.URL.Path, http.StatusTemporaryRedirect)
		} else {
			elsewhere = true
		}
		return rec.Result(), nil
	})}
	f := newFakeServer(t)
	if _, err := bitwarden.Open(t.Context(), f.config(), bitwarden.WithHTTPClient(hc)); err == nil {
		t.Fatal("Open through a redirect succeeded")
	}
	if elsewhere {
		t.Fatal("the redirect was followed")
	}
}

// An SSH key item names where it logs in by its text field "host", several at once, the login kept;
// a hidden host field is not read when listing, and a value with another scheme names nothing.
func TestSSHKeyDestinations(t *testing.T) {
	f := newFakeServer(t)
	key := sshItem(t, "Firewall admin")
	key.fields = []field{
		{secret.SSHHostField, "admin@fw.home.example, ssh://root@nas.home.example:2222 https://web.home.example", 0},
		{secret.SSHPassphraseField, "correct horse", 1},
	}
	f.add("ssh-1", key, fakeCollection)
	hidden := sshItem(t, "Hidden hosts")
	hidden.fields = []field{{secret.SSHHostField, "admin@secret.home.example", 1}}
	f.add("ssh-2", hidden, fakeCollection)
	login := item{typ: 1, name: "Login with a host field", username: "u", password: "p", fields: []field{{secret.SSHHostField, "x.home.example", 0}}}
	f.add("login-1", login, fakeCollection)
	c, err := f.open(t)
	if err != nil {
		t.Fatal(err)
	}
	items, err := c.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]secret.Item{}
	for _, it := range items {
		byName[it.Name] = it
	}
	want := []secret.Destination{
		{Scheme: "ssh", User: "admin", Host: "fw.home.example"},
		{Scheme: "ssh", User: "root", Host: "nas.home.example", Port: "2222"},
	}
	if got := byName["Firewall admin"].Destinations; !slices.Equal(got, want) {
		t.Errorf("destinations %+v, want %+v", got, want)
	}
	if got := byName["Hidden hosts"].Destinations; len(got) != 0 {
		t.Errorf("a hidden host field was read: %+v", got)
	}
	if got := byName["Login with a host field"].Destinations; len(got) != 0 {
		t.Errorf("a login's host field was read: %+v", got)
	}
	m, err := c.Resolve(t.Context(), secret.Ref{Source: "bitwarden", Item: "ssh-1", Field: secret.SSHPassphraseField})
	if err != nil || string(m.(secret.Token).Value) != "correct horse" {
		t.Errorf("passphrase = %#v, %v", m, err)
	}
}
