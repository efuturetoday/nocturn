package bitwarden_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/efuturetoday/nocturn/internal/secret/bitwarden"
)

// This file plays a Bitwarden client writing a vault: the keys an account and an organisation make,
// and items encrypted the way the web vault encrypts them. The fake server and the Vaultwarden test
// both build on it.

// account is an account's client-side keys.
type account struct {
	email      string
	password   string
	iterations int
	master     []byte
	userKey    []byte // 64 bytes: AES key, then MAC key
	priv       *rsa.PrivateKey
}

func newAccount(t *testing.T, email, password string, iterations int) *account {
	t.Helper()
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return &account{
		email: email, password: password, iterations: iterations,
		master:  bitwarden.MasterKeyPBKDF2(password, email, iterations),
		userKey: random(t, 64),
		priv:    priv,
	}
}

func (a *account) passwordHash() string { return bitwarden.MasterPasswordHash(a.master, a.password) }

func (a *account) wrappedUserKey() string {
	return bitwarden.Seal(bitwarden.StretchedMasterKey(a.master), a.userKey)
}

func (a *account) publicKey(t *testing.T) string { return publicKeyB64(t, &a.priv.PublicKey) }

func (a *account) wrappedPrivateKey(t *testing.T) string { return wrapPrivate(t, a.userKey, a.priv) }

// organisation is an organisation's keys.
type organisation struct {
	key  []byte // 64 bytes
	priv *rsa.PrivateKey
}

func newOrganisation(t *testing.T) *organisation {
	t.Helper()
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return &organisation{key: random(t, 64), priv: priv}
}

func (o *organisation) keyFor(a *account) string { return bitwarden.SealRSA(&a.priv.PublicKey, o.key) }

func (o *organisation) seal(s string) string { return bitwarden.Seal(o.key, []byte(s)) }

// field is a custom field; typ 0 text, 1 hidden, 2 boolean.
type field struct {
	name, value string
	typ         int
}

// uri is a login URI with its match type (nil: the account's default).
type uri struct {
	uri   string
	match *int
}

// item is an item in plaintext. cipher encrypts it as a client would, under a key of its own when
// ownKey is set and under the organisation key otherwise.
type item struct {
	typ                          int // 1 login, 2 note, 3 card, 5 SSH key
	name                         string
	username, password, totp     string
	uris                         []uri
	fields                       []field
	sshPrivate, sshPublic, sshFP string
	ownKey                       bool
}

func (it item) cipher(t *testing.T, orgKey []byte) map[string]any {
	t.Helper()
	key := orgKey
	out := map[string]any{"type": it.typ, "favorite": false, "reprompt": 0, "notes": nil}
	if it.ownKey {
		key = random(t, 64)
		out["key"] = bitwarden.Seal(orgKey, key)
	}
	seal := func(s string) any {
		if s == "" {
			return nil
		}
		return bitwarden.Seal(key, []byte(s))
	}
	out["name"] = seal(it.name)
	fields := []map[string]any{}
	for _, f := range it.fields {
		fields = append(fields, map[string]any{"name": seal(f.name), "value": seal(f.value), "type": f.typ})
	}
	out["fields"] = fields
	switch it.typ {
	case 1:
		uris := []map[string]any{}
		for _, u := range it.uris {
			uris = append(uris, map[string]any{"uri": seal(u.uri), "match": u.match})
		}
		out["login"] = map[string]any{
			"username": seal(it.username), "password": seal(it.password), "totp": seal(it.totp), "uris": uris,
		}
	case 2:
		out["secureNote"] = map[string]any{"type": 0}
	case 3:
		out["card"] = map[string]any{"cardholderName": seal("Household"), "number": seal("4111111111111111")}
	case 5:
		out["sshKey"] = map[string]any{
			"privateKey": seal(it.sshPrivate), "publicKey": seal(it.sshPublic), "keyFingerprint": seal(it.sshFP),
		}
	}
	return out
}

// sshItem is an SSH key item holding a fresh Ed25519 key, in the OpenSSH forms Bitwarden stores.
func sshItem(t *testing.T, name string) item {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatal(err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return item{
		typ:        5,
		name:       name,
		sshPrivate: string(pem.EncodeToMemory(block)),
		sshPublic:  strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPub))),
		sshFP:      ssh.FingerprintSHA256(sshPub),
	}
}

func random(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return b
}

func publicKeyB64(t *testing.T, pub *rsa.PublicKey) string {
	t.Helper()
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(der)
}

func wrapPrivate(t *testing.T, key []byte, priv *rsa.PrivateKey) string {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return bitwarden.Seal(key, der)
}
