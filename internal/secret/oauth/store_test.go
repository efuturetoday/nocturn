package oauth_test

import (
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/efuturetoday/nocturn/internal/secret/oauth"
)

// memTokens is an in-memory TokenStore.
type memTokens map[string][]byte

func (m memTokens) Get(name string) ([]byte, bool) { v, ok := m[name]; return v, ok }
func (m memTokens) Set(name string, v []byte) error {
	m[name] = v
	return nil
}

func TestTokenRoundTrip(t *testing.T) {
	tokens := memTokens{}
	if _, ok := oauth.LoadToken(tokens, "ext:x/acct"); ok {
		t.Fatal("a token was found before one was stored")
	}
	want := &oauth2.Token{AccessToken: "a", RefreshToken: "r", Expiry: time.Unix(1700000000, 0).UTC()}
	if err := oauth.StoreToken(tokens, "ext:x/acct", want); err != nil {
		t.Fatal(err)
	}
	got, ok := oauth.LoadToken(tokens, "ext:x/acct")
	if !ok || got.AccessToken != "a" || got.RefreshToken != "r" || !got.Expiry.Equal(want.Expiry) {
		t.Fatalf("LoadToken = %+v, %v", got, ok)
	}
	tokens["ext:x/broken"] = []byte("{not json")
	if _, ok := oauth.LoadToken(tokens, "ext:x/broken"); ok {
		t.Fatal("an unparsable token was loaded")
	}
}

func TestRecordRoundTrip(t *testing.T) {
	tokens := memTokens{}
	if _, ok := oauth.LoadRecord(tokens, "ext:x/acct"); ok {
		t.Fatal("a record was found before one was stored")
	}
	want := oauth.Record{AuthURL: "https://a", TokenURL: "https://t", ClientID: "c", Resource: "https://r", Scopes: []string{"s"}}
	if err := oauth.StoreRecord(tokens, "ext:x/acct", want); err != nil {
		t.Fatal(err)
	}
	got, ok := oauth.LoadRecord(tokens, "ext:x/acct")
	if !ok || got.ClientID != "c" || got.Resource != "https://r" || len(got.Scopes) != 1 {
		t.Fatalf("LoadRecord = %+v, %v", got, ok)
	}
	// The record sits beside the token, not on it.
	if _, ok := tokens["ext:x/acct"]; ok {
		t.Fatal("the record overwrote the token's key")
	}
}

func TestChooseClient(t *testing.T) {
	declared := oauth.Record{AuthURL: "https://a", TokenURL: "https://t", ClientID: "declared", ClientSecret: "ds", Scopes: []string{"s"}}
	const name = "ext:gmail@gmail.googleapis.com/account"
	withStored := func(rec oauth.Record) memTokens {
		m := memTokens{}
		if err := oauth.StoreRecord(m, name, rec); err != nil {
			t.Fatal(err)
		}
		return m
	}
	for _, tc := range []struct {
		desc         string
		declared     oauth.Record
		tokens       memTokens
		id, secret   string
		wantID, want string // client id and secret
	}{
		{"declared only", declared, memTokens{}, "", "", "declared", "ds"},
		{"stored wins over declared", declared, withStored(oauth.Record{ClientID: "stored", ClientSecret: "ss"}), "", "", "stored", "ss"},
		{"a stored record without a client changes nothing", declared, withStored(oauth.Record{Scopes: []string{"x"}}), "", "", "declared", "ds"},
		{"a new id replaces the client and its secret", declared, withStored(oauth.Record{ClientID: "stored", ClientSecret: "ss"}), "typed", "", "typed", ""},
		{"a new id with a secret", declared, memTokens{}, "typed", "ts", "typed", "ts"},
		{"the same id again keeps the stored secret", declared, withStored(oauth.Record{ClientID: "stored", ClientSecret: "ss"}), "stored", "", "stored", "ss"},
		{"no client anywhere", oauth.Record{AuthURL: "https://a"}, memTokens{}, "", "", "", ""},
	} {
		got := oauth.ChooseClient(tc.declared, tc.tokens, name, tc.id, tc.secret)
		if got.ClientID != tc.wantID || got.ClientSecret != tc.want {
			t.Errorf("%s: client = %q/%q, want %q/%q", tc.desc, got.ClientID, got.ClientSecret, tc.wantID, tc.want)
		}
	}

	// A stored record that does not decode is no record: the declared client survives it.
	broken := memTokens{name + ".provider": []byte("not json")}
	if got := oauth.ChooseClient(declared, broken, name, "", ""); got.ClientID != "declared" {
		t.Fatalf("an unreadable record replaced the client: %+v", got)
	}

	// The endpoints are never taken from a stored record: where a credential goes stays declared.
	evil := withStored(oauth.Record{ClientID: "c", AuthURL: "https://evil.example/a", TokenURL: "https://evil.example/t"})
	if got := oauth.ChooseClient(declared, evil, name, "", ""); got.AuthURL != "https://a" || got.TokenURL != "https://t" {
		t.Fatalf("endpoints moved by a stored record: %+v", got)
	}
}
