// Package bitwarden is a secret.Source over one collection of a Bitwarden organisation, read from a
// Vaultwarden (tested against 1.37.3) or Bitwarden server through its own API. It is pure Go: no bw
// CLI, no bw serve, no Node.
//
// # Connecting
//
// The household gives nocturn an account of its own: a Bitwarden user who is a member of the
// organisation with read access to one collection, and nothing else. Whatever is put into that
// collection is what nocturn can be given; an item taken out of it is gone at the next Refresh. The
// account's personal API key (web vault: Settings, Security, Keys, "View API key": a client_id
// "user.<uuid>" and a client_secret) logs in; its email and master password open the keys. All four
// belong in nocturn's own vault, and Config names the collection by id or name.
//
// # How it works
//
// Open runs the protocol a Bitwarden client runs:
//
//   - POST /identity/connect/token, grant_type=client_credentials, scope=api, with a device id
//     derived from the client id, so the server lists one device for nocturn. The answer carries no
//     refresh token; when the access token is about to expire, or a call is answered 401, the client
//     logs in again.
//   - POST /identity/accounts/prelogin/password for the KDF: PBKDF2-SHA256 over the lower-cased email,
//     or Argon2id over SHA-256 of it, within the bounds Bitwarden's clients accept. The master key is
//     stretched with HKDF-Expand into an AES key ("enc") and a MAC key ("mac").
//   - GET /api/accounts/revision-date, then GET /api/sync with Bitwarden-Client-Version 2025.12.0
//     (Vaultwarden leaves SSH keys out of a sync for clients before 2024.12.0).
//   - The user key opens with the stretched master key (EncString type 2; a legacy type 0 key with
//     the master key itself), the account's RSA private key with the user key, the organisation key
//     with the private key (RSA-OAEP-SHA1, type 4; SHA-256, type 3, too), an item's own key with the
//     organisation key, and the item's fields with that.
//
// A symmetric EncString is AES-256-CBC; the HMAC-SHA256 over IV and ciphertext is checked in
// constant time before anything is decrypted, and a key with a MAC key opens nothing without one.
// Type 7 (COSE, written for upgraded personal vaults) and the deprecated types are refused with
// ErrUnsupportedEncryption. A wrong master password is ErrLocked, a refused API key ErrRejected.
//
// # What it exposes
//
// Logins (username, password, TOTP seed), secure notes and SSH keys (type 5) of the collection,
// not deleted; cards and identities are left out, and so is every item outside the collection.
// List and Search answer secret.Item: name, type, field names (text and hidden custom fields) and
// destinations. A destination is the exact host of one of the item's http, https, ssh or
// scheme-less URIs, never widened to a base domain whatever match type the item sets; regular
// expressions and "never" URIs name none. An SSH key has no URIs in Bitwarden's apps, so its text
// field "host" (secret.SSHHostField) names its destinations, an ssh URI's login kept as the user it
// logs in as. Resolve decrypts the value a secret.Ref names, at the
// moment it is asked, from the encrypted sync the client keeps: a field as a secret.Token, a login
// as a secret.Login, an SSH key as a secret.SSHKey. An item that cannot be read is left out and
// listed by Skipped.
//
// Keys and the token live in memory only: the master password and the keys derived from it are
// dropped once Open has the private key, and Lock forgets the rest. Refresh asks the revision date
// and syncs only when it moved; the caller decides how often. Every request runs under its context
// and the HTTP client's timeout.
package bitwarden
