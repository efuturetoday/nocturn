package bitwarden

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1" //nolint:gosec // type 4 is RSA-OAEP-SHA1
	"crypto/sha256"
	"encoding/base64"
)

// This file is the other side of the protocol, for tests: what a Bitwarden client does when it
// writes. Nothing here is compiled into nocturn.

// sealIV encrypts plaintext under k with the given IV: type 2, or type 0 for a key without a MAC
// key.
func sealIV(k symmetricKey, iv, plaintext []byte) string {
	n := aes.BlockSize - len(plaintext)%aes.BlockSize
	padded := append([]byte{}, plaintext...)
	for range n {
		padded = append(padded, byte(n))
	}
	block, err := aes.NewCipher(k.enc)
	if err != nil {
		panic(err)
	}
	ct := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(ct, padded)
	if k.mac == nil {
		return "0." + b64(iv) + "|" + b64(ct)
	}
	m := hmac.New(sha256.New, k.mac)
	m.Write(iv)
	m.Write(ct)
	return "2." + b64(iv) + "|" + b64(ct) + "|" + b64(m.Sum(nil))
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

// Seal encrypts plaintext under a 64-byte key (AES key, then MAC key) as a type 2 EncString with a
// random IV, as a Bitwarden client writes one.
func Seal(key64, plaintext []byte) string {
	k, err := keyFrom64(key64)
	if err != nil {
		panic(err)
	}
	iv := make([]byte, aes.BlockSize)
	_, _ = rand.Read(iv)
	return sealIV(k, iv, plaintext)
}

// SealRSA wraps plaintext to pub as a type 4 EncString (RSA-OAEP-SHA1), as an organisation key is
// wrapped to a member.
func SealRSA(pub *rsa.PublicKey, plaintext []byte) string {
	ct, err := rsa.EncryptOAEP(sha1.New(), rand.Reader, pub, plaintext, nil) //nolint:gosec // see the import
	if err != nil {
		panic(err)
	}
	return "4." + b64(ct)
}

// MasterKeyPBKDF2 is the master key of an account with PBKDF2-SHA256.
func MasterKeyPBKDF2(password, email string, iterations int) []byte {
	k, err := masterKey(password, email, kdfParams{typ: kdfPBKDF2, iterations: iterations})
	if err != nil {
		panic(err)
	}
	return k
}

// MasterKeyArgon2id is the master key of an account with Argon2id.
func MasterKeyArgon2id(password, email string, iterations, memoryMiB, parallelism int) []byte {
	k, err := masterKey(password, email, kdfParams{typ: kdfArgon2id, iterations: iterations, memoryMiB: memoryMiB, parallelism: parallelism})
	if err != nil {
		panic(err)
	}
	return k
}

// StretchedMasterKey is the stretched master key as 64 bytes, the key a user key is sealed under.
func StretchedMasterKey(master []byte) []byte {
	k, err := stretch(master)
	if err != nil {
		panic(err)
	}
	return append(k.enc, k.mac...)
}

// MasterPasswordHash is what a client sends the server to prove the password: PBKDF2-SHA256 of the
// master key salted with the password, one round.
func MasterPasswordHash(master []byte, password string) string {
	h, err := pbkdf2.Key(sha256.New, string(master), []byte(password), 1, 32)
	if err != nil {
		panic(err)
	}
	return b64(h)
}

// DeviceID is the device identifier the client logs in with for a client id.
func DeviceID(clientID string) string { return deviceID(clientID) }
