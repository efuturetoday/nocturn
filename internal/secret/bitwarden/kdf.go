package bitwarden

import (
	"crypto/hkdf"
	"crypto/pbkdf2"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// kdfType is the account's key derivation function, as prelogin numbers it.
type kdfType int

const (
	kdfPBKDF2   kdfType = 0
	kdfArgon2id kdfType = 1
)

// kdfParams are the account's KDF settings. Memory is in MiB, as the server states it.
type kdfParams struct {
	typ         kdfType
	iterations  int
	memoryMiB   int
	parallelism int
}

// The bounds Bitwarden's clients accept. A server stating parameters outside them is refused rather
// than followed: too few rounds weakens nothing the server could see, but too many is a way to stall
// the daemon, and an unknown function is a guess.
const (
	minPBKDF2Iterations = 5_000
	maxPBKDF2Iterations = 2_000_000
	maxArgon2Iterations = 10
	minArgon2MemoryMiB  = 15
	maxArgon2MemoryMiB  = 1024
	maxArgon2Threads    = 16
)

func (p kdfParams) validate() error {
	switch p.typ {
	case kdfPBKDF2:
		if p.iterations < minPBKDF2Iterations || p.iterations > maxPBKDF2Iterations {
			return fmt.Errorf("PBKDF2 with %d iterations: %w", p.iterations, ErrUnsupportedEncryption)
		}
	case kdfArgon2id:
		if p.iterations < 1 || p.iterations > maxArgon2Iterations ||
			p.memoryMiB < minArgon2MemoryMiB || p.memoryMiB > maxArgon2MemoryMiB ||
			p.parallelism < 1 || p.parallelism > maxArgon2Threads {
			return fmt.Errorf("Argon2id with %d iterations, %d MiB, %d threads: %w", p.iterations, p.memoryMiB, p.parallelism, ErrUnsupportedEncryption)
		}
	default:
		return fmt.Errorf("KDF type %d: %w", p.typ, ErrUnsupportedEncryption)
	}
	return nil
}

// normaliseEmail is the salt's form of an address, as Bitwarden's clients make it.
func normaliseEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// masterKey derives the 32-byte master key from the master password. The salt is the normalised
// email: as it is for PBKDF2-SHA256, and through SHA-256 for Argon2id.
func masterKey(password, email string, p kdfParams) ([]byte, error) {
	if err := p.validate(); err != nil {
		return nil, err
	}
	salt := normaliseEmail(email)
	switch p.typ {
	case kdfPBKDF2:
		k, err := pbkdf2.Key(sha256.New, password, []byte(salt), p.iterations, 32)
		if err != nil {
			return nil, fmt.Errorf("PBKDF2: %w", err)
		}
		return k, nil
	default: // kdfArgon2id, checked by validate
		sum := sha256.Sum256([]byte(salt))
		pw := []byte(password)
		defer clear(pw)
		return argon2.IDKey(pw, sum[:], uint32(p.iterations), uint32(p.memoryMiB)*1024, uint8(p.parallelism), 32), nil
	}
}

// stretch expands the master key into an AES key and a MAC key with HKDF-Expand (no extract step,
// the master key is the pseudorandom key), infos "enc" and "mac".
func stretch(master []byte) (symmetricKey, error) {
	enc, err := hkdf.Expand(sha256.New, master, "enc", 32)
	if err != nil {
		return symmetricKey{}, fmt.Errorf("HKDF enc: %w", err)
	}
	mac, err := hkdf.Expand(sha256.New, master, "mac", 32)
	if err != nil {
		return symmetricKey{}, fmt.Errorf("HKDF mac: %w", err)
	}
	return symmetricKey{enc: enc, mac: mac}, nil
}

// unwrapUserKey opens the account's user key with the master key: a type 2 key under the stretched
// master key, or a legacy type 0 key under the master key itself. A MAC that does not verify means
// the password is wrong, and says so with ErrLocked.
func unwrapUserKey(wrapped string, master []byte) (symmetricKey, error) {
	e, err := parseEncString(wrapped)
	if err != nil {
		return symmetricKey{}, fmt.Errorf("user key: %w", err)
	}
	var k symmetricKey
	switch e.typ {
	case encAESCBC256HMAC:
		if k, err = stretch(master); err != nil {
			return symmetricKey{}, err
		}
		defer k.wipe()
	case encAESCBC256:
		k = symmetricKey{enc: master}
	default:
		return symmetricKey{}, fmt.Errorf("user key wrapped as EncString type %d: %w", e.typ, ErrUnsupportedEncryption)
	}
	raw, err := k.decrypt(e)
	if err != nil {
		if e.typ == encAESCBC256 {
			// Without a MAC, a wrong password shows only as broken padding or a wrong length.
			return symmetricKey{}, fmt.Errorf("user key: %w", ErrLocked)
		}
		if errors.Is(err, ErrIntegrity) {
			return symmetricKey{}, fmt.Errorf("user key does not open: %w", ErrLocked)
		}
		return symmetricKey{}, fmt.Errorf("user key: %w", err)
	}
	defer clear(raw)
	uk, err := keyFrom64(raw)
	if err != nil {
		if e.typ == encAESCBC256 {
			return symmetricKey{}, fmt.Errorf("user key: %w", ErrLocked)
		}
		return symmetricKey{}, fmt.Errorf("user key: %w", err)
	}
	return uk, nil
}
