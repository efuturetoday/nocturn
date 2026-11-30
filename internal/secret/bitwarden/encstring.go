package bitwarden

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rsa"
	"crypto/sha1" //nolint:gosec // RSA-OAEP-SHA1 is EncString type 4, the type organisation keys are wrapped in.
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"hash"
	"strconv"
	"strings"
)

// encType is an EncString's type, the number before its dot.
type encType int

// The EncString types Bitwarden defines. Only 0, 2, 3 and 4 are decrypted.
const (
	encAESCBC256         encType = 0 // AES-256-CBC, no MAC: only a legacy user key under the master key
	encAESCBC128HMAC     encType = 1 // deprecated
	encAESCBC256HMAC     encType = 2 // AES-256-CBC with HMAC-SHA256 over iv‖data
	encRSAOAEPSHA256     encType = 3
	encRSAOAEPSHA1       encType = 4 // how an organisation key is wrapped to a member's public key
	encRSAOAEPSHA256HMAC encType = 5 // deprecated
	encRSAOAEPSHA1HMAC   encType = 6 // deprecated
	encCOSE              encType = 7 // COSE Encrypt0, XChaCha20-Poly1305: upgraded personal vaults
)

// encString is a parsed EncString: "<type>.<b64 iv>|<b64 data>|<b64 mac>" for the symmetric types,
// "<type>.<b64 data>" for the RSA ones.
type encString struct {
	typ  encType
	iv   []byte
	data []byte
	mac  []byte
}

// parseEncString parses s. A string without a type header is read the way Bitwarden's clients read
// one: two parts are type 0, three are type 1. Types the client does not decrypt are refused here,
// with ErrUnsupportedEncryption, before any key is touched.
func parseEncString(s string) (encString, error) {
	head, body, ok := strings.Cut(s, ".")
	var typ encType
	if ok {
		n, err := strconv.Atoi(head)
		if err != nil {
			return encString{}, fmt.Errorf("EncString type %q: %w", head, ErrMalformed)
		}
		typ = encType(n)
	} else {
		body = s
		switch strings.Count(s, "|") {
		case 1:
			typ = encAESCBC256
		case 2:
			typ = encAESCBC128HMAC
		default:
			return encString{}, fmt.Errorf("EncString without a type: %w", ErrMalformed)
		}
	}
	parts := strings.Split(body, "|")
	switch typ {
	case encAESCBC256:
		if len(parts) != 2 {
			return encString{}, fmt.Errorf("EncString type 0: %d parts, want 2: %w", len(parts), ErrMalformed)
		}
		iv, data, err := decodeParts(parts[0], parts[1])
		if err != nil {
			return encString{}, err
		}
		return checkCBC(encString{typ: typ, iv: iv, data: data})
	case encAESCBC256HMAC:
		if len(parts) != 3 {
			return encString{}, fmt.Errorf("EncString type 2: %d parts, want 3: %w", len(parts), ErrMalformed)
		}
		iv, data, err := decodeParts(parts[0], parts[1])
		if err != nil {
			return encString{}, err
		}
		mac, err := base64.StdEncoding.DecodeString(parts[2])
		if err != nil || len(mac) != sha256.Size {
			return encString{}, fmt.Errorf("EncString MAC: %w", ErrMalformed)
		}
		return checkCBC(encString{typ: typ, iv: iv, data: data, mac: mac})
	case encRSAOAEPSHA256, encRSAOAEPSHA1:
		if len(parts) != 1 {
			return encString{}, fmt.Errorf("EncString type %d: %d parts, want 1: %w", typ, len(parts), ErrMalformed)
		}
		data, err := base64.StdEncoding.DecodeString(parts[0])
		if err != nil || len(data) == 0 {
			return encString{}, fmt.Errorf("EncString data: %w", ErrMalformed)
		}
		return encString{typ: typ, data: data}, nil
	case encCOSE:
		return encString{}, fmt.Errorf("EncString type 7 (COSE, written by upgraded personal vaults) is not implemented: %w", ErrUnsupportedEncryption)
	case encAESCBC128HMAC, encRSAOAEPSHA256HMAC, encRSAOAEPSHA1HMAC:
		return encString{}, fmt.Errorf("EncString type %d is deprecated: %w", typ, ErrUnsupportedEncryption)
	default:
		return encString{}, fmt.Errorf("EncString type %d: %w", typ, ErrUnsupportedEncryption)
	}
}

func decodeParts(ivB64, dataB64 string) (iv, data []byte, err error) {
	iv, err = base64.StdEncoding.DecodeString(ivB64)
	if err != nil {
		return nil, nil, fmt.Errorf("EncString IV: %w", ErrMalformed)
	}
	data, err = base64.StdEncoding.DecodeString(dataB64)
	if err != nil {
		return nil, nil, fmt.Errorf("EncString data: %w", ErrMalformed)
	}
	return iv, data, nil
}

func checkCBC(e encString) (encString, error) {
	if len(e.iv) != aes.BlockSize || len(e.data) == 0 || len(e.data)%aes.BlockSize != 0 {
		return encString{}, fmt.Errorf("EncString type %d: IV %d bytes, data %d bytes: %w", e.typ, len(e.iv), len(e.data), ErrMalformed)
	}
	return e, nil
}

// symmetricKey is an AES-256 key with its HMAC-SHA256 key. A key without a MAC key is the master
// key itself, which only ever decrypts a legacy (type 0) user key.
type symmetricKey struct {
	enc []byte
	mac []byte
}

// keyFrom64 reads a decrypted user, organisation or cipher key: 32 bytes of AES key, then 32 of
// MAC key. It copies, so the caller may wipe what it passed.
func keyFrom64(b []byte) (symmetricKey, error) {
	if len(b) != 64 {
		return symmetricKey{}, fmt.Errorf("symmetric key of %d bytes, want 64: %w", len(b), ErrUnsupportedEncryption)
	}
	k := symmetricKey{enc: make([]byte, 32), mac: make([]byte, 32)}
	copy(k.enc, b[:32])
	copy(k.mac, b[32:])
	return k, nil
}

func (k symmetricKey) valid() bool { return len(k.enc) == 32 }

func (k symmetricKey) wipe() {
	clear(k.enc)
	clear(k.mac)
}

// decrypt opens a symmetric EncString. A key with a MAC key opens type 2 only, and checks the MAC
// in constant time before it decrypts anything; a key without one opens type 0 only. So a server
// cannot strip a MAC and have the client decrypt what it altered.
func (k symmetricKey) decrypt(e encString) ([]byte, error) {
	if !k.valid() {
		return nil, ErrLocked
	}
	switch {
	case k.mac != nil && e.typ == encAESCBC256HMAC:
		m := hmac.New(sha256.New, k.mac)
		m.Write(e.iv)
		m.Write(e.data)
		if !hmac.Equal(m.Sum(nil), e.mac) {
			return nil, ErrIntegrity
		}
	case k.mac == nil && e.typ == encAESCBC256:
	case k.mac != nil:
		return nil, fmt.Errorf("EncString type %d under a key with a MAC key, want type 2: %w", e.typ, ErrUnsupportedEncryption)
	default:
		return nil, fmt.Errorf("EncString type %d under a key without a MAC key, want type 0: %w", e.typ, ErrUnsupportedEncryption)
	}
	block, err := aes.NewCipher(k.enc)
	if err != nil {
		return nil, fmt.Errorf("AES key: %w", err)
	}
	out := make([]byte, len(e.data))
	cipher.NewCBCDecrypter(block, e.iv).CryptBlocks(out, e.data)
	return unpad(out)
}

// decryptString parses and opens s; the empty string (a field the server sent as null) is nil.
func (k symmetricKey) decryptString(s string) ([]byte, error) {
	if s == "" {
		return nil, nil
	}
	e, err := parseEncString(s)
	if err != nil {
		return nil, err
	}
	return k.decrypt(e)
}

func unpad(b []byte) ([]byte, error) {
	n := int(b[len(b)-1])
	if n == 0 || n > aes.BlockSize || n > len(b) {
		return nil, fmt.Errorf("PKCS#7 padding: %w", ErrMalformed)
	}
	for _, p := range b[len(b)-n:] {
		if int(p) != n {
			return nil, fmt.Errorf("PKCS#7 padding: %w", ErrMalformed)
		}
	}
	return b[:len(b)-n], nil
}

// decryptRSA opens an RSA EncString (type 3 or 4) with the account's private key.
func decryptRSA(priv *rsa.PrivateKey, e encString) ([]byte, error) {
	if priv == nil {
		return nil, ErrLocked
	}
	var h hash.Hash
	switch e.typ {
	case encRSAOAEPSHA256:
		h = sha256.New()
	case encRSAOAEPSHA1:
		h = sha1.New() //nolint:gosec // see the import
	default:
		return nil, fmt.Errorf("EncString type %d is not RSA: %w", e.typ, ErrUnsupportedEncryption)
	}
	out, err := rsa.DecryptOAEP(h, nil, priv, e.data, nil)
	if err != nil {
		return nil, fmt.Errorf("RSA-OAEP: %w", ErrIntegrity)
	}
	return out, nil
}
