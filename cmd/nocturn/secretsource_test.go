package main

import (
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/internal/secret/provider"
)

// A provider's credentials come one per line in its order, and a missing one is refused rather than
// stored empty.
func TestReadSourceCredentials(t *testing.T) {
	p, _ := provider.Lookup("bitwarden")
	c, err := readSourceCredentials(p, strings.NewReader("user.1\r\nsecret\nme@home.example\nmaster pw"), false)
	if err != nil {
		t.Fatal(err)
	}
	if c["client_id"] != "user.1" || c["client_secret"] != "secret" || c["email"] != "me@home.example" || c["master_password"] != "master pw" {
		t.Fatalf("%+v", c)
	}
	if _, err := readSourceCredentials(p, strings.NewReader("user.1\nsecret\n\nmaster"), false); err == nil {
		t.Fatal("an empty email was accepted")
	}
	if _, err := readSourceCredentials(p, strings.NewReader("user.1\nsecret\n"), false); err == nil {
		t.Fatal("two lines were accepted")
	}
}
