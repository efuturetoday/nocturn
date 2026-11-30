package secret_test

import (
	"context"
	"encoding/base64"
	"errors"
	"testing"

	"github.com/efuturetoday/nocturn/internal/secret"
)

func TestParseRef(t *testing.T) {
	tests := []struct {
		in   string
		want secret.Ref
	}{
		{"bitwarden:0f9c", secret.Ref{Source: "bitwarden", Item: "0f9c"}},
		{"bitwarden:0f9c/api token", secret.Ref{Source: "bitwarden", Item: "0f9c", Field: "api token"}},
		{"bitwarden:0f9c/a/b", secret.Ref{Source: "bitwarden", Item: "0f9c", Field: "a/b"}},
		{"vault:ext:home@api.example.com/token", secret.Ref{Source: "vault", Item: "ext:home@api.example.com", Field: "token"}},
	}
	for _, tt := range tests {
		got, err := secret.ParseRef(tt.in)
		if err != nil {
			t.Fatalf("ParseRef(%q): %v", tt.in, err)
		}
		if got != tt.want {
			t.Fatalf("ParseRef(%q) = %+v, want %+v", tt.in, got, tt.want)
		}
		if got.String() != tt.in {
			t.Fatalf("String() = %q, want %q", got.String(), tt.in)
		}
	}
}

func TestParseRef_Refuses(t *testing.T) {
	for _, in := range []string{"", "noitem", ":item", "Vault:x", "vault:", "vault:/field", "vault:item/", "bit warden:x"} {
		if _, err := secret.ParseRef(in); !errors.Is(err, secret.ErrBadRef) {
			t.Fatalf("ParseRef(%q) err = %v, want ErrBadRef", in, err)
		}
	}
}

func TestMatchItem(t *testing.T) {
	item := secret.Item{
		Name:         "Portainer API",
		Destinations: []secret.Destination{{Scheme: "https", Host: "portainer.home.example"}},
		Fields:       []string{"X-API-Key"},
	}
	for _, q := range []string{"", "portainer", "API", "home.example", "x-api"} {
		if !secret.MatchItem(item, q) {
			t.Fatalf("MatchItem(%q) = false", q)
		}
	}
	if secret.MatchItem(item, "grafana") {
		t.Fatal("MatchItem(grafana) = true")
	}
}

// The vault behind the Source interface resolves exactly what the injector's default resolver
// injects, and a binding fed through SourceResolver stamps the same header.
func TestVaultSource_SameValueAsTheInjector(t *testing.T) {
	ctx := context.Background()
	store := secret.NewStore()
	const name = "ext:home@api.example.com/token"
	store.Set(name, []byte("tok-123"))
	src := secret.NewVaultSource(store)

	items, err := src.List(ctx)
	if err != nil || len(items) != 1 {
		t.Fatalf("List = %v, %v", items, err)
	}
	if items[0].Type != secret.ItemValue || items[0].Name != name {
		t.Fatalf("item = %+v", items[0])
	}
	ref, err := secret.ParseRef(items[0].Ref.String())
	if err != nil || ref != items[0].Ref {
		t.Fatalf("listed ref %v does not round-trip: %v, %v", items[0].Ref, ref, err)
	}
	m, err := src.Resolve(ctx, ref)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if tok, ok := m.(secret.Token); !ok || string(tok.Value) != "tok-123" {
		t.Fatalf("material = %#v", m)
	}

	in := secret.NewInjector(store, secret.Binding{Secret: name, Host: "api.example.com", Header: "Authorization", Prefix: "Bearer "})
	direct := &secret.Request{}
	if _, err := in.InjectMatching(ctx, direct, "api.example.com"); err != nil {
		t.Fatal(err)
	}
	in.SetResolver(name, secret.SourceResolver(src, ref))
	viaSource := &secret.Request{}
	if _, err := in.InjectMatching(ctx, viaSource, "api.example.com"); err != nil {
		t.Fatal(err)
	}
	if direct.Headers["Authorization"] != "Bearer tok-123" || viaSource.Headers["Authorization"] != direct.Headers["Authorization"] {
		t.Fatalf("direct %q, via source %q", direct.Headers["Authorization"], viaSource.Headers["Authorization"])
	}

	if _, err := src.Resolve(ctx, secret.Ref{Source: "vault", Item: "missing"}); !errors.Is(err, secret.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if hits, _ := src.Search(ctx, "nothing-like-it"); len(hits) != 0 {
		t.Fatalf("Search = %v", hits)
	}
}

func TestHeaderValue(t *testing.T) {
	v, err := secret.HeaderValue(secret.Login{Username: "admin", Password: []byte("pw:1")})
	if err != nil {
		t.Fatal(err)
	}
	if want := base64.StdEncoding.EncodeToString([]byte("admin:pw:1")); string(v) != want {
		t.Fatalf("login = %q, want %q", v, want)
	}
	if _, err := secret.HeaderValue(secret.SSHKey{PrivateKey: []byte("k")}); !errors.Is(err, secret.ErrWrongMaterial) {
		t.Fatalf("ssh key: %v", err)
	}
}

// A resolver handed a reference to another source fails closed instead of asking the wrong one.
func TestSourceResolver_RefusesAForeignRef(t *testing.T) {
	src := secret.NewVaultSource(secret.NewStore())
	_, err := secret.SourceResolver(src, secret.Ref{Source: "bitwarden", Item: "x"}).Value(context.Background())
	if !errors.Is(err, secret.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestSources(t *testing.T) {
	store := secret.NewStore()
	store.Set("k", []byte("v"))
	srcs, err := secret.NewSources(secret.NewVaultSource(store))
	if err != nil {
		t.Fatal(err)
	}
	if m, err := srcs.Resolve(context.Background(), secret.Ref{Source: "vault", Item: "k"}); err != nil || string(m.(secret.Token).Value) != "v" {
		t.Fatalf("Resolve = %v, %v", m, err)
	}
	if _, err := srcs.Resolve(context.Background(), secret.Ref{Source: "bitwarden", Item: "k"}); !errors.Is(err, secret.ErrNotFound) {
		t.Fatalf("unknown source: %v", err)
	}
	if _, err := secret.NewSources(secret.NewVaultSource(store), secret.NewVaultSource(store)); err == nil {
		t.Fatal("two sources of one name accepted")
	}
}
