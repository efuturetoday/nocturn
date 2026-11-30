package provider

import (
	"testing"
)

func TestRegistryDeclarationsHold(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range All() {
		if err := p.validate(); err != nil {
			t.Error(err)
		}
		if seen[p.Type] {
			t.Errorf("provider %q is registered twice", p.Type)
		}
		seen[p.Type] = true
	}
}

func TestBitwardenChecks(t *testing.T) {
	p, ok := Lookup("bitwarden")
	if !ok {
		t.Fatal("no bitwarden provider")
	}
	if err := p.CheckSettings(map[string]string{"url": "https://vault.example", "collection": "nocturn"}); err != nil {
		t.Errorf("valid settings refused: %v", err)
	}
	for name, s := range map[string]map[string]string{
		"plain http":     {"url": "http://vault.example", "collection": "nocturn"},
		"no collection":  {"url": "https://vault.example"},
		"undeclared":     {"url": "https://vault.example", "collection": "c", "colour": "red"},
		"not a url":      {"url": "vault.example", "collection": "c"},
		"credential too": {"url": "https://vault.example", "collection": "c", "email": "a@b"},
	} {
		if err := p.CheckSettings(s); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	full := map[string]string{"client_id": "user.x", "client_secret": "s", "email": "e", "master_password": "m"}
	if err := p.CheckCredentials(full); err != nil {
		t.Errorf("all four refused: %v", err)
	}
	missing := map[string]string{"client_id": "user.x", "client_secret": "s", "email": "e"}
	if err := p.CheckCredentials(missing); err == nil {
		t.Error("three of four accepted")
	}
	if got := p.CredentialNames(); len(got) != 4 || got[0] != "client_id" || got[3] != "master_password" {
		t.Errorf("credential order = %v", got)
	}
	if !p.IsPinned("url") || p.IsPinned("collection") {
		t.Error("only the server is pinned to the credentials")
	}
}
