package egress_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/egress"
	"github.com/efuturetoday/nocturn/internal/netgate"
	"github.com/efuturetoday/nocturn/internal/secret"
)

const storedSecret = "SUPERSECRETVALUE123"

// guard builds a Guard over a store holding storedSecret, with inj as its injector (may be nil).
func guard(t *testing.T, inj *secret.Injector) *egress.Guard {
	t.Helper()
	store := secret.NewStore()
	store.Set("api", []byte(storedSecret))
	g, err := egress.New(inj, secret.NewScanner(store))
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func hostOf(t *testing.T, raw string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u.Host
}

// policy builds gate machinery whose policy is decide, recording every host it was asked about.
func policy(decide func(host string) gate.Ruling, asked *[]string) context.Context {
	return gate.With(context.Background(), gate.PolicyFunc(func(_ context.Context, a gate.Action) gate.Ruling {
		if a.Kind != netgate.Kind {
			return gate.Denied()
		}
		if asked != nil {
			*asked = append(*asked, a.Target)
		}
		return decide(a.Target)
	}), gate.NewMemGrants(), nil)
}

func allow(string) gate.Ruling { return gate.Allowed() }

func readAll(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// counting serves body and counts the requests it saw.
func counting(body string) (*httptest.Server, *atomic.Int32) {
	var n atomic.Int32
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n.Add(1)
		_, _ = w.Write([]byte(body))
	})), &n
}

func TestNew_RequiresScanner(t *testing.T) {
	if _, err := egress.New(nil, nil); err == nil {
		t.Fatal("New without a scanner succeeded")
	}
}

func TestDo_GatesTheHost(t *testing.T) {
	srv, hits := counting("ok")
	defer srv.Close()
	var asked []string

	_, err := guard(t, nil).Do(policy(func(string) gate.Ruling { return gate.Denied() }, &asked), egress.Request{Method: http.MethodGet, URL: srv.URL})
	if !errors.Is(err, gate.ErrDenied) {
		t.Fatalf("Do = %v, want a gate denial", err)
	}
	if hits.Load() != 0 {
		t.Fatal("a denied request reached the server")
	}
	if len(asked) != 1 || asked[0] != hostOf(t, srv.URL) {
		t.Fatalf("gate asked about %v, want the server's host", asked)
	}
}

// Without gate machinery the request is refused: the gate fails closed (ADR-21).
func TestDo_BareContextFailsClosed(t *testing.T) {
	srv, hits := counting("ok")
	defer srv.Close()
	if _, err := guard(t, nil).Do(context.Background(), egress.Request{Method: http.MethodGet, URL: srv.URL}); !errors.Is(err, gate.ErrDeniedUnconfigured) {
		t.Fatalf("Do = %v, want ErrDeniedUnconfigured", err)
	}
	if hits.Load() != 0 {
		t.Fatal("the request went out")
	}
}

func TestDo_RefusesBadURLs(t *testing.T) {
	ctx := policy(allow, nil)
	for _, raw := range []string{"", "not a url", "ftp://example.com/x", "/relative", "https://user:pass@example.com/"} {
		if _, err := guard(t, nil).Do(ctx, egress.Request{Method: http.MethodGet, URL: raw}); err == nil {
			t.Errorf("Do(%q) succeeded", raw)
		}
	}
}

// The scan covers the URL, the body and the caller's header values.
func TestDo_EgressScanBlocksEveryPart(t *testing.T) {
	srv, hits := counting("ok")
	defer srv.Close()
	ctx := policy(allow, nil)
	for name, r := range map[string]egress.Request{
		"url":    {Method: http.MethodGet, URL: srv.URL + "/?k=" + storedSecret},
		"body":   {Method: http.MethodPost, URL: srv.URL, Body: []byte(`{"k":"` + storedSecret + `"}`)},
		"header": {Method: http.MethodGet, URL: srv.URL, Header: http.Header{"X-Note": {storedSecret}}},
	} {
		if _, err := guard(t, nil).Do(ctx, r); !errors.Is(err, secret.ErrLeaked) {
			t.Errorf("%s: Do = %v, want ErrLeaked", name, err)
		}
	}
	if hits.Load() != 0 {
		t.Fatalf("%d leaking requests reached the server", hits.Load())
	}
}

// A credential bound to the host is injected host-side, after the scan, so the host's own bearer is
// never mistaken for a leak, and only for its own host.
func TestDo_InjectsCredentialForItsHost(t *testing.T) {
	var got atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.Store(r.Header.Get("Authorization"))
	}))
	defer srv.Close()

	store := secret.NewStore()
	store.Set("tok", []byte("BEARER-XYZ"))
	inj := secret.NewInjector(store, secret.Binding{Secret: "tok", Host: hostOf(t, srv.URL), Header: "Authorization", Prefix: "Bearer "})
	g, err := egress.New(inj, secret.NewScanner(store)) // the scanner knows the bearer too
	if err != nil {
		t.Fatal(err)
	}
	resp, err := g.Do(policy(allow, nil), egress.Request{Method: http.MethodGet, URL: srv.URL})
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	resp.Body.Close()
	if got.Load() != "Bearer BEARER-XYZ" {
		t.Fatalf("Authorization = %q, want the injected bearer", got.Load())
	}
}

func TestDo_InjectionFailureSendsNothing(t *testing.T) {
	srv, hits := counting("ok")
	defer srv.Close()
	inj := secret.NewInjector(secret.NewStore(), secret.Binding{Secret: "missing", Host: hostOf(t, srv.URL), Header: "Authorization", Prefix: "Bearer "})
	if _, err := guard(t, inj).Do(policy(allow, nil), egress.Request{Method: http.MethodGet, URL: srv.URL}); err == nil || !strings.Contains(err.Error(), "credential injection") {
		t.Fatalf("Do = %v, want a credential injection error", err)
	}
	if hits.Load() != 0 {
		t.Fatal("the request went out half-authenticated")
	}
}

// The whole body is redacted, so a stored value spanning lines (a PEM key) is found too.
func TestDo_RedactsTheWholeBody(t *testing.T) {
	multi := "-----BEGIN KEY-----\nAAAA1111\nBBBB2222\n-----END KEY-----"
	srv, _ := counting("before " + storedSecret + " middle " + multi + " after")
	defer srv.Close()
	store := secret.NewStore()
	store.Set("api", []byte(storedSecret))
	store.Set("pem", []byte(multi))
	g, err := egress.New(nil, secret.NewScanner(store))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := g.Do(policy(allow, nil), egress.Request{Method: http.MethodGet, URL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	body := readAll(t, resp)
	if strings.Contains(body, storedSecret) || strings.Contains(body, "AAAA1111") {
		t.Fatalf("a stored value reached the caller: %q", body)
	}
	if !strings.Contains(body, "before") || !strings.Contains(body, "after") {
		t.Fatalf("redaction lost the surrounding text: %q", body)
	}
}

// A streamed body is redacted line by line and still arrives in full.
func TestDo_StreamRedactsPerLine(t *testing.T) {
	srv, _ := counting("data: one\ndata: " + storedSecret + "\ndata: three\n")
	defer srv.Close()
	resp, err := guard(t, nil).Do(policy(allow, nil), egress.Request{Method: http.MethodGet, URL: srv.URL, Stream: true})
	if err != nil {
		t.Fatal(err)
	}
	body := readAll(t, resp)
	if strings.Contains(body, storedSecret) {
		t.Fatalf("the stored value reached the caller: %q", body)
	}
	if !strings.Contains(body, "data: one\n") || !strings.Contains(body, "data: three\n") {
		t.Fatalf("stream lost its lines: %q", body)
	}
}

func TestDo_CapsTheBody(t *testing.T) {
	srv, _ := counting(strings.Repeat("x", 1000))
	defer srv.Close()
	for _, stream := range []bool{false, true} {
		resp, err := guard(t, nil).Do(policy(allow, nil), egress.Request{Method: http.MethodGet, URL: srv.URL, Limit: 100, Stream: stream})
		if err != nil {
			t.Fatal(err)
		}
		if n := len(readAll(t, resp)); n != 100 {
			t.Errorf("stream=%v: body = %d bytes, want 100", stream, n)
		}
	}
}

// redirecting answers every request with a redirect to target.
func redirecting(target string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target, http.StatusFound)
	}))
}

// Every hop is gated on its own host: a denied redirect target is never reached.
func TestDo_RedirectIsGatedAgain(t *testing.T) {
	target, hits := counting("ok")
	defer target.Close()
	srv := redirecting(target.URL)
	defer srv.Close()
	deniedHost := hostOf(t, target.URL)
	var asked []string

	ctx := policy(func(h string) gate.Ruling {
		if h == deniedHost {
			return gate.Denied()
		}
		return gate.Allowed()
	}, &asked)
	if _, err := guard(t, nil).Do(ctx, egress.Request{Method: http.MethodGet, URL: srv.URL}); !errors.Is(err, gate.ErrDenied) {
		t.Fatalf("Do = %v, want the redirect's gate denial", err)
	}
	if hits.Load() != 0 {
		t.Fatal("the denied redirect target was reached")
	}
	if len(asked) != 2 || asked[1] != deniedHost {
		t.Fatalf("gate asked about %v, want both hosts", asked)
	}
}

func TestDo_RedirectAllowedIsFollowed(t *testing.T) {
	target, hits := counting("landed")
	defer target.Close()
	srv := redirecting(target.URL)
	defer srv.Close()
	resp, err := guard(t, nil).Do(policy(allow, nil), egress.Request{Method: http.MethodGet, URL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	if body := readAll(t, resp); body != "landed" || hits.Load() != 1 {
		t.Fatalf("body = %q hits = %d, want the redirect followed", body, hits.Load())
	}
}

func TestDo_RedirectWithCredentialsRefused(t *testing.T) {
	target, hits := counting("ok")
	defer target.Close()
	u, _ := url.Parse(target.URL)
	u.User = url.UserPassword("u", "p")
	srv := redirecting(u.String())
	defer srv.Close()
	if _, err := guard(t, nil).Do(policy(allow, nil), egress.Request{Method: http.MethodGet, URL: srv.URL}); err == nil {
		t.Fatal("a redirect carrying credentials was followed")
	}
	if hits.Load() != 0 {
		t.Fatal("the target was reached")
	}
}

func TestDo_RedirectEgressScanned(t *testing.T) {
	target, hits := counting("ok")
	defer target.Close()
	srv := redirecting(target.URL + "/?k=" + storedSecret)
	defer srv.Close()
	if _, err := guard(t, nil).Do(policy(allow, nil), egress.Request{Method: http.MethodGet, URL: srv.URL}); !errors.Is(err, secret.ErrLeaked) {
		t.Fatalf("Do = %v, want ErrLeaked from the redirect", err)
	}
	if hits.Load() != 0 {
		t.Fatal("the leaking redirect target was reached")
	}
}

// Ungated traffic asks nobody and works on a bare context, but it may not leave its host.
func TestDo_UngatedSkipsTheGateOnly(t *testing.T) {
	srv, _ := counting("ok")
	defer srv.Close()
	resp, err := guard(t, nil).Do(context.Background(), egress.Request{Method: http.MethodGet, URL: srv.URL, Ungated: true})
	if err != nil {
		t.Fatalf("ungated Do = %v", err)
	}
	resp.Body.Close()

	// Scanning still applies.
	if _, err := guard(t, nil).Do(context.Background(), egress.Request{Method: http.MethodGet, URL: srv.URL + "/?k=" + storedSecret, Ungated: true}); !errors.Is(err, secret.ErrLeaked) {
		t.Fatalf("ungated leak = %v, want ErrLeaked", err)
	}
}

func TestDo_UngatedRedirectStaysOnHost(t *testing.T) {
	other, hits := counting("elsewhere")
	defer other.Close()
	srv := redirecting(other.URL)
	defer srv.Close()
	_, err := guard(t, nil).Do(context.Background(), egress.Request{Method: http.MethodGet, URL: srv.URL, Ungated: true})
	if err == nil || !strings.Contains(err.Error(), "stays on its host") {
		t.Fatalf("Do = %v, want the off-host refusal", err)
	}
	if hits.Load() != 0 {
		t.Fatal("the other host was reached")
	}

	// A redirect on the same host is fine.
	mux := http.NewServeMux()
	mux.HandleFunc("/a", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/b", http.StatusFound) })
	mux.HandleFunc("/b", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("b")) })
	same := httptest.NewServer(mux)
	defer same.Close()
	resp, err := guard(t, nil).Do(context.Background(), egress.Request{Method: http.MethodGet, URL: same.URL + "/a", Ungated: true})
	if err != nil {
		t.Fatalf("same-host redirect: %v", err)
	}
	if body := readAll(t, resp); body != "b" {
		t.Fatalf("body = %q, want b", body)
	}
}

func TestSafeHeaders(t *testing.T) {
	h := http.Header{
		"Set-Cookie":       {"session=abc"},
		"Www-Authenticate": {"Bearer"},
		"X-Echo":           {"k=" + storedSecret},
		"X-Multi":          {"first", "second"},
		"Content-Type":     {"text/plain"},
	}
	got := guard(t, nil).SafeHeaders(h)
	if _, ok := got["Set-Cookie"]; ok {
		t.Error("Set-Cookie survived")
	}
	if _, ok := got["Www-Authenticate"]; ok {
		t.Error("Www-Authenticate survived")
	}
	if strings.Contains(got["X-Echo"], storedSecret) {
		t.Errorf("X-Echo not redacted: %q", got["X-Echo"])
	}
	if got["X-Multi"] != "first" || got["Content-Type"] != "text/plain" {
		t.Errorf("headers = %v", got)
	}
}

// fakeSecrets places one secret for one host and refuses everything else, recording what it was asked.
type fakeSecrets struct {
	alias, host string
	asked       []egress.SecretUse
}

func (f *fakeSecrets) Use(_ context.Context, use egress.SecretUse) (secret.Placed, error) {
	f.asked = append(f.asked, use)
	if use.Alias != f.alias || use.URL.Host != f.host {
		return secret.Placed{}, errors.New("off in the tree")
	}
	return secret.Placed{Header: "X-Api-Key", Value: "named-secret-value", Known: [][]byte{[]byte("named-secret-value")}}, nil
}

// A secret named by alias reaches the server host-side, an echo of it is redacted, a refusal sends
// nothing, and a redirect may not carry it to another host.
func TestDo_NamedSecret(t *testing.T) {
	var got atomic.Value
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.Store("other:" + r.Header.Get("X-Api-Key"))
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/away" {
			http.Redirect(w, r, other.URL+"/", http.StatusFound)
			return
		}
		got.Store(r.Header.Get("X-Api-Key"))
		_, _ = io.WriteString(w, "you sent "+r.Header.Get("X-Api-Key"))
	}))
	defer srv.Close()

	secrets := &fakeSecrets{alias: "portainer-api", host: hostOf(t, srv.URL)}
	g, err := egress.New(nil, secret.NewScanner(secret.NewStore()), egress.WithSecrets(secrets))
	if err != nil {
		t.Fatal(err)
	}
	ctx := policy(allow, nil)
	resp, err := g.Do(ctx, egress.Request{Method: http.MethodGet, URL: srv.URL + "/", As: "portainer-api"})
	if err != nil {
		t.Fatal(err)
	}
	if body := readAll(t, resp); strings.Contains(body, "named-secret-value") {
		t.Fatalf("the echo reached the caller: %q", body)
	}
	if got.Load() != "named-secret-value" {
		t.Fatalf("the server saw %v", got.Load())
	}

	got.Store("")
	if _, err := g.Do(ctx, egress.Request{Method: http.MethodGet, URL: srv.URL + "/", As: "other-secret"}); err == nil {
		t.Fatal("a refused secret was sent")
	}
	if got.Load() != "" {
		t.Fatalf("a refused request reached the server: %v", got.Load())
	}

	if _, err := g.Do(ctx, egress.Request{Method: http.MethodGet, URL: srv.URL + "/away", As: "portainer-api"}); err == nil {
		t.Fatal("a redirect carried the secret off its host")
	}
	if v := got.Load(); v != "" {
		t.Fatalf("the other host saw %v", v)
	}

	plain, err := egress.New(nil, secret.NewScanner(secret.NewStore()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plain.Do(ctx, egress.Request{Method: http.MethodGet, URL: srv.URL + "/", As: "portainer-api"}); err == nil {
		t.Fatal("a guard without secrets sent a request naming one")
	}
}

const (
	storedKey = "f7c2a9e4-5b1d-4e8a-9c3f-2d6b8e0a1f47"
	demoKey   = "00000000-0000-0000-0000-000000000002"
)

// queryGuard is a Guard whose injector puts storedKey into the apikey parameter of a request to host.
func queryGuard(t *testing.T, host string) *egress.Guard {
	t.Helper()
	store := secret.NewStore()
	store.Set("key", []byte(storedKey))
	inj := secret.NewInjector(store, secret.Binding{Secret: "key", Host: host, Query: "apikey"})
	g, err := egress.New(inj, secret.NewScanner(store))
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// A query credential is set on the URL that is sent: it replaces the value the caller put under its
// name (a public demo key), keeps every other parameter, and a response echoing it is redacted.
func TestDo_InjectsAQueryCredential(t *testing.T) {
	var got atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.Store(r.URL.RawQuery)
		_, _ = w.Write([]byte("you sent " + r.URL.Query().Get("apikey")))
	}))
	defer srv.Close()
	resp, err := queryGuard(t, hostOf(t, srv.URL)).Do(policy(allow, nil), egress.Request{Method: http.MethodGet,
		URL: srv.URL + "/json/list.php?lat=52.5&lng=13.4&apikey=" + demoKey + "&type=e5"})
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	body := readAll(t, resp)
	if q := got.Load(); q != "lat=52.5&lng=13.4&type=e5&apikey="+storedKey {
		t.Fatalf("query sent = %q", q)
	}
	if strings.Contains(body, storedKey) {
		t.Fatalf("the echoed key reached the caller: %q", body)
	}
	if strings.Contains(resp.Request.URL.String(), storedKey) {
		t.Fatalf("the response's request names the injected URL: %s", resp.Request.URL)
	}
}

// A query credential is bound to its host: another host gets the caller's URL as it was built.
func TestDo_QueryCredentialStaysOnItsHost(t *testing.T) {
	var got atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got.Store(r.URL.RawQuery)
	}))
	defer srv.Close()
	resp, err := queryGuard(t, "api.example.com").Do(policy(allow, nil), egress.Request{Method: http.MethodGet, URL: srv.URL + "/?apikey=" + demoKey})
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	resp.Body.Close()
	if q := got.Load(); q != "apikey="+demoKey {
		t.Fatalf("query sent to another host = %q", q)
	}
}

// A redirect to another host does not carry the injected key: the Location names its own query.
func TestDo_QueryCredentialDoesNotFollowARedirect(t *testing.T) {
	var got atomic.Value
	target := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got.Store(r.URL.RawQuery)
	}))
	defer target.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/moved?lat=1", http.StatusFound)
	}))
	defer srv.Close()
	resp, err := queryGuard(t, hostOf(t, srv.URL)).Do(policy(allow, nil), egress.Request{Method: http.MethodGet, URL: srv.URL + "/?lat=1"})
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	resp.Body.Close()
	if q, _ := got.Load().(string); q != "lat=1" || strings.Contains(q, storedKey) {
		t.Fatalf("the redirect target saw %q", q)
	}
}

// An error from the HTTP client names the caller's URL, never the one with the key in it.
func TestDo_ErrorsDoNotNameTheInjectedURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	host := hostOf(t, srv.URL)
	srv.Close() // nothing listens: the client fails
	_, err := queryGuard(t, host).Do(policy(allow, nil), egress.Request{Method: http.MethodGet, URL: "http://" + host + "/?lat=1"})
	if err == nil {
		t.Fatal("a request to nothing succeeded")
	}
	if strings.Contains(err.Error(), storedKey) || !strings.Contains(err.Error(), "lat=1") {
		t.Fatalf("err = %v", err)
	}
}
