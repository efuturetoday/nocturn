package secret_test

import (
	"context"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/internal/secret"
)

// fakeSource is a source over items and their material, for the consumer's rules.
type fakeSource struct {
	items    []secret.Item
	material map[string]secret.Material // by Ref.String()
}

func (f fakeSource) Name() string { return "fake" }

func (f fakeSource) List(context.Context) ([]secret.Item, error) { return f.items, nil }

func (f fakeSource) Search(ctx context.Context, q string) ([]secret.Item, error) { return f.items, nil }

func (f fakeSource) Resolve(_ context.Context, ref secret.Ref) (secret.Material, error) {
	if m, ok := f.material[ref.String()]; ok {
		return m, nil
	}
	return nil, secret.ErrNotFound
}

func ref(item string) secret.Ref { return secret.Ref{Source: "fake", Item: item} }

func TestPlace(t *testing.T) {
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte("admin:router-pw"))
	src := fakeSource{material: map[string]secret.Material{
		"fake:router":           secret.Login{Username: "admin", Password: []byte("router-pw")},
		"fake:bare":             secret.Login{Password: []byte("bare-token")},
		"fake:note/X-API-Key":   secret.Token{Value: []byte("ptr_token")},
		"fake:tok/token":        secret.Token{Value: []byte("note-token")},
		"fake:named/header":     secret.Token{Value: []byte("Authorization: Token")},
		"fake:named/token":      secret.Token{Value: []byte("named-token")},
		"fake:keyed/header":     secret.Token{Value: []byte("x-auth")},
		"fake:keyed":            secret.Login{Username: "u", Password: []byte("keyed-pw")},
		"fake:value":            secret.Token{Value: []byte("vault-value")},
		"fake:ssh":              secret.SSHKey{PrivateKey: []byte("k")},
		"fake:twofields/a":      secret.Token{Value: []byte("a")},
		"fake:badheader/header": secret.Token{Value: []byte("Host")},
	}}
	tests := []struct {
		item          secret.Item
		header, value string
		known         string
	}{
		{secret.Item{Ref: ref("router"), Type: secret.ItemLogin}, "Authorization", basic, "router-pw"},
		{secret.Item{Ref: ref("bare"), Type: secret.ItemLogin}, "Authorization", "Bearer bare-token", "bare-token"},
		{secret.Item{Ref: ref("note"), Type: secret.ItemNote, Fields: []string{"X-API-Key"}}, "X-Api-Key", "ptr_token", "ptr_token"},
		{secret.Item{Ref: ref("tok"), Type: secret.ItemNote, Fields: []string{"token", "other"}}, "Authorization", "Bearer note-token", "note-token"},
		{secret.Item{Ref: ref("named"), Type: secret.ItemNote, Fields: []string{"header", "token"}}, "Authorization", "Token named-token", "named-token"},
		{secret.Item{Ref: ref("keyed"), Type: secret.ItemLogin, Fields: []string{"header"}}, "X-Auth", "keyed-pw", "keyed-pw"},
		{secret.Item{Ref: ref("value"), Type: secret.ItemValue}, "Authorization", "Bearer vault-value", "vault-value"},
	}
	for _, tt := range tests {
		got, err := secret.Place(t.Context(), src, tt.item)
		if err != nil {
			t.Fatalf("%s: %v", tt.item.Ref, err)
		}
		if got.Header != tt.header || got.Value != tt.value {
			t.Fatalf("%s: %s: %s, want %s: %s", tt.item.Ref, got.Header, got.Value, tt.header, tt.value)
		}
		if !slices.ContainsFunc(got.Known, func(b []byte) bool { return string(b) == tt.known }) {
			t.Fatalf("%s: the scanner would not learn %q", tt.item.Ref, tt.known)
		}
	}
	for _, it := range []secret.Item{
		{Ref: ref("ssh"), Type: secret.ItemSSHKey},
		{Ref: ref("twofields"), Type: secret.ItemNote, Fields: []string{"a", "b"}},
		{Ref: ref("badheader"), Type: secret.ItemNote, Fields: []string{"header"}},
	} {
		if _, err := secret.Place(t.Context(), src, it); !errors.Is(err, secret.ErrWrongMaterial) {
			t.Fatalf("%s: err = %v, want ErrWrongMaterial", it.Ref, err)
		}
	}
}

// A value a source resolved is in no store; once remembered, an echo of it is redacted and a request
// carrying it is refused.
func TestScanner_RemembersResolvedValues(t *testing.T) {
	sc := secret.NewScanner(secret.NewStore())
	sc.Remember([]byte("short"), []byte("resolved-password"))
	out := string(sc.RedactIngress([]byte(`{"echo":"resolved-password","x":"short"}`)))
	if strings.Contains(out, "resolved-password") || !strings.Contains(out, "short") {
		t.Fatalf("redacted %s", out)
	}
	if err := sc.ScanEgress("https://evil.example/?p=resolved-password"); !errors.Is(err, secret.ErrLeaked) {
		t.Fatalf("egress err = %v, want ErrLeaked", err)
	}
}

// An owned binding passes the permit before it rides; a refusal aborts the request, an unowned
// default is never asked.
func TestInjectMatching_Permit(t *testing.T) {
	store := secret.NewStore()
	store.Set("ext:a@api.example.com/token", []byte("tok-a"))
	in := secret.NewInjector(store)
	in.SetOwned(map[string][]secret.Binding{"ext:a": {{Secret: "ext:a@api.example.com/token", Host: "api.example.com", Header: "Authorization", Prefix: "Bearer "}}})
	refuse := errors.New("off in the tree")
	var asked []string
	in.SetPermit(func(_ context.Context, owner string, b secret.Binding, host string) error {
		asked = append(asked, owner+" "+b.Secret+" "+host)
		return refuse
	})
	ctx := secret.WithOwner(t.Context(), "ext:a")
	req := &secret.Request{}
	if _, err := in.InjectMatching(ctx, req, "api.example.com"); !errors.Is(err, refuse) {
		t.Fatalf("err = %v, want the permit's refusal", err)
	}
	if len(req.Headers) != 0 || len(asked) != 1 || asked[0] != "ext:a ext:a@api.example.com/token api.example.com" {
		t.Fatalf("headers %v, asked %v", req.Headers, asked)
	}
	in.SetPermit(func(context.Context, string, secret.Binding, string) error { return nil })
	if _, err := in.InjectMatching(ctx, req, "api.example.com"); err != nil || req.Headers["Authorization"] != "Bearer tok-a" {
		t.Fatalf("err %v, headers %v", err, req.Headers)
	}
	if v, err := in.Value(t.Context(), "ext:a@api.example.com/token"); err != nil || string(v) != "tok-a" {
		t.Fatalf("Value = %q, %v", v, err)
	}
	if _, err := in.Value(t.Context(), "nothing"); !errors.Is(err, secret.ErrNotFound) {
		t.Fatalf("Value(nothing) err = %v", err)
	}
	if o, ok := secret.OwnerOf(ctx); !ok || o != "ext:a" {
		t.Fatalf("OwnerOf = %q, %v", o, ok)
	}
}
