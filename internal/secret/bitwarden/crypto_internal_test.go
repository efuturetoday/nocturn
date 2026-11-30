package bitwarden

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/internal/secret"
)

// The known answers below were computed outside Go, so they check this code against another
// implementation rather than against itself: PBKDF2 and HKDF with Python's hashlib and hmac,
// Argon2id with `openssl kdf ... ARGON2ID`, the EncString with `openssl enc -aes-256-cbc` and
// Python's hmac. Inputs: password "correct horse battery staple", email " Household@Example.com ".
const (
	katPassword = "correct horse battery staple"
	katEmail    = " Household@Example.com "

	katPBKDF2Master = "0c2e3cdde0d3873dc4f788d9fcb05cd43a1f3988d491a39222c9cb02b9967919" // 5000 rounds
	katStretchEnc   = "31c31bea85b5aae21f3256076cc1157f521b54ac3abb1087f6f144ec5174505f"
	katStretchMac   = "518e0380d5766a5d3bb6271a2cf5c5908df32f9cf3a8b8b71863ca9984df4127"
	katPasswordHash = "yLA7LZY2xz08ZGW+XhTo/RkJ5MUalPp8E9uzOeVVdE4="
	katArgon2Master = "678f8893255e984c0c6bef79b938f55b3d824f7ce69921f2773d2c18bfd7edb3" // t=3, 16 MiB, p=2

	// "nocturn" under enc key 00..1f, MAC key 20..3f, IV 64..73.
	katEncString = "2.ZGVmZ2hpamtsbW5vcHFycw==|tYv2VlC/BXe3BDZyp/lQgQ==|k8/eE8h/lhWl+vb9Gx1HOZjFGwMCgD9MNClBqDUR+Bk="
)

func unhex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func seq(from, n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(from + i)
	}
	return b
}

func katKey() symmetricKey { return symmetricKey{enc: seq(0, 32), mac: seq(32, 32)} }

func TestMasterKey_PBKDF2(t *testing.T) {
	mk, err := masterKey(katPassword, katEmail, kdfParams{typ: kdfPBKDF2, iterations: 5000})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(mk, unhex(t, katPBKDF2Master)) {
		t.Fatalf("master key %x", mk)
	}
	if got := MasterPasswordHash(mk, katPassword); got != katPasswordHash {
		t.Fatalf("password hash %s", got)
	}
	k, err := stretch(mk)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(k.enc, unhex(t, katStretchEnc)) || !bytes.Equal(k.mac, unhex(t, katStretchMac)) {
		t.Fatalf("stretched enc %x mac %x", k.enc, k.mac)
	}
}

func TestMasterKey_Argon2idSaltIsTheEmailsHash(t *testing.T) {
	mk, err := masterKey(katPassword, katEmail, kdfParams{typ: kdfArgon2id, iterations: 3, memoryMiB: 16, parallelism: 2})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(mk, unhex(t, katArgon2Master)) {
		t.Fatalf("master key %x", mk)
	}
}

func TestKDFParams_OutOfBoundsRefused(t *testing.T) {
	for _, p := range []kdfParams{
		{typ: kdfPBKDF2, iterations: 4999},
		{typ: kdfPBKDF2, iterations: 2_000_001},
		{typ: kdfArgon2id, iterations: 0, memoryMiB: 64, parallelism: 4},
		{typ: kdfArgon2id, iterations: 3, memoryMiB: 2048, parallelism: 4},
		{typ: kdfArgon2id, iterations: 3, memoryMiB: 64, parallelism: 0},
		{typ: 2, iterations: 600_000},
	} {
		if _, err := masterKey("pw", "a@b.c", p); !errors.Is(err, ErrUnsupportedEncryption) {
			t.Fatalf("%+v: err = %v", p, err)
		}
	}
}

func TestEncString_KnownAnswer(t *testing.T) {
	got, err := katKey().decryptString(katEncString)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "nocturn" {
		t.Fatalf("plaintext %q", got)
	}
	if again := sealIV(katKey(), seq(100, 16), []byte("nocturn")); again != katEncString {
		t.Fatalf("sealIV = %s", again)
	}
}

// Every bit of IV, ciphertext and MAC is covered: a flip anywhere fails the MAC before anything is
// decrypted.
func TestEncString_AlteredFailsTheMAC(t *testing.T) {
	e, err := parseEncString(katEncString)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []*[]byte{&e.iv, &e.data, &e.mac} {
		for i := range len(*part) * 8 {
			altered := e
			buf := bytes.Clone(*part)
			buf[i/8] ^= 1 << (i % 8)
			switch part {
			case &e.iv:
				altered.iv = buf
			case &e.data:
				altered.data = buf
			default:
				altered.mac = buf
			}
			if _, err := katKey().decrypt(altered); !errors.Is(err, ErrIntegrity) {
				t.Fatalf("bit %d altered: err = %v", i, err)
			}
		}
	}
	wrong := symmetricKey{enc: seq(0, 32), mac: seq(33, 32)}
	if _, err := wrong.decryptString(katEncString); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("wrong MAC key: %v", err)
	}
}

func TestEncString_Refused(t *testing.T) {
	iv, ct := b64(seq(100, 16)), b64(seq(0, 16))
	tests := []struct {
		in   string
		want error
	}{
		{"7.oQEDBFAAAQIDBAUGBwgJCgsMDQ4P", ErrUnsupportedEncryption},
		{"1." + iv + "|" + ct + "|" + b64(seq(0, 32)), ErrUnsupportedEncryption},
		{iv + "|" + ct + "|" + b64(seq(0, 32)), ErrUnsupportedEncryption}, // headerless, three parts: type 1
		{"5." + ct + "|" + b64(seq(0, 32)), ErrUnsupportedEncryption},
		{"6." + ct + "|" + b64(seq(0, 32)), ErrUnsupportedEncryption},
		{"9." + ct, ErrUnsupportedEncryption},
		{"x." + ct, ErrMalformed},
		{"2." + iv + "|" + ct, ErrMalformed},
		{"2." + iv + "|" + b64(seq(0, 15)) + "|" + b64(seq(0, 32)), ErrMalformed},
		{"2." + b64(seq(0, 8)) + "|" + ct + "|" + b64(seq(0, 32)), ErrMalformed},
		{"2." + iv + "|" + ct + "|" + b64(seq(0, 16)), ErrMalformed},
		{"2." + iv + "|" + ct + "|!!", ErrMalformed},
		{"4." + ct + "|" + ct, ErrMalformed},
		{"no header", ErrMalformed},
	}
	for _, tt := range tests {
		if _, err := parseEncString(tt.in); !errors.Is(err, tt.want) {
			t.Fatalf("parseEncString(%q) err = %v, want %v", tt.in, err, tt.want)
		}
	}
	// Type 7 is refused loudly: the error names it.
	if _, err := parseEncString("7.oQED"); err == nil || !strings.Contains(err.Error(), "COSE") {
		t.Fatalf("type 7: %v", err)
	}
}

// A key with a MAC key opens type 2 only, and the bare master key type 0 only: a server cannot
// strip a MAC and have the client decrypt what it altered.
func TestEncString_TypeMustFitTheKey(t *testing.T) {
	legacy := sealIV(symmetricKey{enc: seq(0, 32)}, seq(100, 16), []byte("x"))
	if _, err := katKey().decryptString(legacy); !errors.Is(err, ErrUnsupportedEncryption) {
		t.Fatalf("type 0 under a MAC key: %v", err)
	}
	if _, err := (symmetricKey{enc: seq(0, 32)}).decryptString(katEncString); !errors.Is(err, ErrUnsupportedEncryption) {
		t.Fatalf("type 2 under a bare key: %v", err)
	}
	if got, err := (symmetricKey{enc: seq(0, 32)}).decryptString(legacy); err != nil || string(got) != "x" {
		t.Fatalf("type 0 under the bare key: %q, %v", got, err)
	}
	if _, err := (symmetricKey{}).decryptString(katEncString); !errors.Is(err, ErrLocked) {
		t.Fatalf("no key: %v", err)
	}
}

func TestUnwrapUserKey(t *testing.T) {
	mk := MasterKeyPBKDF2(katPassword, katEmail, 5000)
	userKey := seq(7, 64)
	wrapped := Seal(StretchedMasterKey(mk), userKey)

	got, err := unwrapUserKey(wrapped, mk)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(append(got.enc, got.mac...), userKey) {
		t.Fatal("user key differs")
	}
	if _, err := unwrapUserKey(wrapped, MasterKeyPBKDF2("wrong", katEmail, 5000)); !errors.Is(err, ErrLocked) {
		t.Fatalf("wrong password: %v", err)
	}

	legacy := sealIV(symmetricKey{enc: mk}, seq(1, 16), userKey)
	got, err = unwrapUserKey(legacy, mk)
	if err != nil || !bytes.Equal(append(got.enc, got.mac...), userKey) {
		t.Fatalf("legacy user key: %v", err)
	}
	if _, err := unwrapUserKey(legacy, MasterKeyPBKDF2("wrong", katEmail, 5000)); !errors.Is(err, ErrLocked) {
		t.Fatalf("legacy, wrong password: %v", err)
	}
	if _, err := unwrapUserKey("7.oQED", mk); !errors.Is(err, ErrUnsupportedEncryption) {
		t.Fatalf("COSE user key: %v", err)
	}
}

func TestPrivateAndOrganisationKeys(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	userKey := katKey()
	got, err := privateKey(userKey, sealIV(userKey, seq(9, 16), der))
	if err != nil {
		t.Fatal(err)
	}
	if !got.Equal(priv) {
		t.Fatal("private key differs")
	}

	orgRaw := seq(50, 64)
	org, err := orgKey(got, SealRSA(&priv.PublicKey, orgRaw))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(append(org.enc, org.mac...), orgRaw) {
		t.Fatal("organisation key differs")
	}

	other, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := orgKey(other, SealRSA(&priv.PublicKey, orgRaw)); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("someone else's private key: %v", err)
	}
	if _, err := orgKey(got, Seal(orgRaw, orgRaw)); !errors.Is(err, ErrUnsupportedEncryption) {
		t.Fatalf("organisation key not RSA-wrapped: %v", err)
	}
	if _, err := orgKey(got, SealRSA(&priv.PublicKey, orgRaw[:32])); !errors.Is(err, ErrUnsupportedEncryption) {
		t.Fatalf("32-byte organisation key: %v", err)
	}
}

func TestItemKey_PerCipher(t *testing.T) {
	org := katKey()
	own := seq(80, 64)
	ci := syncCipher{Key: sealIV(org, seq(3, 16), own)}
	k, err := itemKey(org, ci)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(append(k.enc, k.mac...), own) {
		t.Fatal("cipher key differs")
	}
	k, err = itemKey(org, syncCipher{})
	if err != nil || !bytes.Equal(k.enc, org.enc) || !bytes.Equal(k.mac, org.mac) {
		t.Fatalf("no cipher key: %v", err)
	}
	k.wipe()
	if org.enc[0] != 0 || org.enc[1] != 1 {
		t.Fatal("wiping the item key wiped the organisation key")
	}
}

func TestDestinationOf(t *testing.T) {
	regex, never, domain := uriMatchRegex, uriMatchNever, 0
	tests := []struct {
		uri   string
		match *int
		want  secret.Destination
		ok    bool
	}{
		{"https://Portainer.Home.Example:9443/api", nil, secret.Destination{Scheme: "https", Host: "portainer.home.example", Port: "9443"}, true},
		{"router.home.example", nil, secret.Destination{Host: "router.home.example"}, true},
		{"https://grafana.home.example/", &domain, secret.Destination{Scheme: "https", Host: "grafana.home.example"}, true},
		{"ssh://nas.home.example:2222", nil, secret.Destination{Scheme: "ssh", Host: "nas.home.example", Port: "2222"}, true},
		{"http://[::1]:8080", nil, secret.Destination{Scheme: "http", Host: "::1", Port: "8080"}, true},
		{"https://example.com.", nil, secret.Destination{Scheme: "https", Host: "example.com"}, true},
		{`^https://.*\.example\.com$`, &regex, secret.Destination{}, false},
		{"https://x.example", &never, secret.Destination{}, false},
		{"androidapp://com.example.app", nil, secret.Destination{}, false},
		{"https://*.example.com", nil, secret.Destination{}, false},
		{"", nil, secret.Destination{}, false},
	}
	for _, tt := range tests {
		got, ok := destinationOf(tt.uri, tt.match)
		if ok != tt.ok || got != tt.want {
			t.Fatalf("destinationOf(%q) = %+v, %v; want %+v, %v", tt.uri, got, ok, tt.want, tt.ok)
		}
	}
}

func TestDeviceID_StableUUID(t *testing.T) {
	a, b := deviceID("user.1"), deviceID("user.1")
	if a != b || a == deviceID("user.2") {
		t.Fatalf("device ids %s %s", a, b)
	}
	if len(a) != 36 || a[14] != '5' || strings.Count(a, "-") != 4 {
		t.Fatalf("not a UUID: %s", a)
	}
}

func TestBaseURL(t *testing.T) {
	for _, ok := range []string{"https://vault.example", "https://vault.example/sub/", "http://127.0.0.1:8080", "http://localhost:80", "http://[::1]:80"} {
		if _, err := baseURL(ok); err != nil {
			t.Fatalf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "vault.example", "http://vault.example", "http://10.0.0.1", "ftp://vault.example"} {
		if _, err := baseURL(bad); err == nil {
			t.Fatalf("%s accepted", bad)
		}
	}
}

func TestUnpad(t *testing.T) {
	for _, bad := range [][]byte{seq(0, 16), append(seq(1, 15), 17), append(seq(1, 14), 1, 2)} {
		if _, err := unpad(bad); !errors.Is(err, ErrMalformed) {
			t.Fatalf("unpad(%v) = %v", bad, err)
		}
	}
}
