package secret

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// This file is the source concern: a place secrets come from (nocturn's own vault, a Bitwarden
// collection), described by metadata and resolved, host-side, into typed material at the moment it
// is used. The model may be shown an Item; it is never shown Material.

// ErrWrongMaterial is returned when a resolved secret is not the kind its use needs: a note named
// without a field, or an SSH key asked to ride an HTTP header.
var ErrWrongMaterial = errors.New("secret material does not fit its use")

// ErrBadRef is returned by ParseRef for a string that is not "<source>:<item>[/<field>]".
var ErrBadRef = errors.New("malformed secret reference")

// Ref names material in a source: "<source>:<item>[/<field>]". Item is the source's own stable id
// (a Bitwarden cipher id, a vault entry's name); Field names one custom field of the item, or is
// empty for the item's own material.
type Ref struct {
	Source string
	Item   string
	Field  string
}

// ParseRef reads "<source>:<item>[/<field>]". The source ends at the first colon and the item at
// the first slash after it, so a field name may itself contain slashes. The source is lower-case
// letters, digits and hyphens; item and source must not be empty, nor the field when a slash is
// there.
func ParseRef(s string) (Ref, error) {
	source, rest, ok := strings.Cut(s, ":")
	if !ok || !validSourceName(source) {
		return Ref{}, fmt.Errorf("%w %q: want <source>:<item>[/<field>]", ErrBadRef, s)
	}
	item, field, hasField := strings.Cut(rest, "/")
	if item == "" || (hasField && field == "") {
		return Ref{}, fmt.Errorf("%w %q: empty item or field", ErrBadRef, s)
	}
	return Ref{Source: source, Item: item, Field: field}, nil
}

// String is the reference in the grammar ParseRef reads.
func (r Ref) String() string {
	if r.Field == "" {
		return r.Source + ":" + r.Item
	}
	return r.Source + ":" + r.Item + "/" + r.Field
}

func validSourceName(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
			return false
		}
	}
	return true
}

// ItemType is what a source says an item is. The zero value is not a type, so an item a source
// forgot to type matches no use.
type ItemType int

// The item types a source can expose.
const (
	// ItemValue is a single opaque value: an entry of nocturn's own vault.
	ItemValue ItemType = iota + 1
	// ItemLogin is a username, a password and a TOTP seed, plus custom fields.
	ItemLogin
	// ItemNote is a secure note; only its custom fields are material, never its text.
	ItemNote
	// ItemSSHKey is a private key with its public key and fingerprint. Its destinations are the
	// SSHHostField's values (an SSH key item has no URIs of its own) and its ssh:// URIs, its
	// passphrase, when the key has one, the SSHPassphraseField.
	ItemSSHKey
)

func (t ItemType) String() string {
	switch t {
	case ItemValue:
		return "value"
	case ItemLogin:
		return "login"
	case ItemNote:
		return "note"
	case ItemSSHKey:
		return "ssh-key"
	default:
		return fmt.Sprintf("ItemType(%d)", int(t))
	}
}

// Destination is a place an item's material may be sent: an exact host, never a domain and its
// subdomains. Scheme, Port and User are what the item's URI said, empty when it said nothing; User
// is the login an SSH key is used as there ("ssh://admin@fw.example"), and nothing else reads it.
type Destination struct {
	Scheme string
	User   string
	Host   string
	Port   string
}

func (d Destination) String() string {
	host := d.Host
	if d.Port != "" {
		host += ":" + d.Port
	}
	if d.User != "" {
		host = d.User + "@" + host
	}
	if d.Scheme == "" {
		return host
	}
	return d.Scheme + "://" + host
}

// The custom fields an SSH key item names its destinations and its passphrase in.
const (
	// SSHHostField holds where the key logs in: "admin@fw.example", "ssh://admin@fw.example:2222",
	// several separated by spaces or commas. A host is not secret, so a source reads it when listing.
	SSHHostField = "host"
	// SSHPassphraseField holds the passphrase of an encrypted key, resolved with the key at use.
	SSHPassphraseField = "passphrase"
)

// Item is what a source says about one secret: everything that may be shown, nothing that may not.
// It never carries a value, a username or a note.
type Item struct {
	Ref          Ref // the reference of the item's own material
	Name         string
	Type         ItemType
	Destinations []Destination
	Fields       []string // names of the item's custom fields, each resolvable as Ref.Field
}

// Material is a secret's value, typed as its source types it: Token, Login or SSHKey. It exists
// host-side only, for the moment of its use.
type Material interface {
	material()
}

// Token is a single value: an API token, a custom field, a vault entry.
type Token struct {
	Value []byte
}

// Login is a username with its password and, when the item has one, its TOTP seed (an otpauth://
// URI or a bare base32 secret, as the store holds it).
type Login struct {
	Username string
	Password []byte
	TOTP     []byte
}

// SSHKey is a private key (OpenSSH PEM) with its public key and fingerprint.
type SSHKey struct {
	PrivateKey  []byte
	PublicKey   string
	Fingerprint string
}

func (Token) material()  {}
func (Login) material()  {}
func (SSHKey) material() {}

// Source is a place secrets come from. Search and List answer metadata only; Resolve answers
// material and is called host-side, at the moment of use, never to show anything.
type Source interface {
	// Name is the reference prefix this source answers to: "vault", "bitwarden".
	Name() string
	// List returns every item the source exposes, for mirroring them somewhere.
	List(ctx context.Context) ([]Item, error)
	// Search returns the items MatchItem accepts for query; an empty query matches every item.
	Search(ctx context.Context, query string) ([]Item, error)
	// Resolve returns the material ref names. ErrNotFound when the source has no such item or
	// field, ErrWrongMaterial when the item has no material of its own and no field is named.
	Resolve(ctx context.Context, ref Ref) (Material, error)
}

// Mirror is a source nocturn mirrors into its permission tree and keeps unlocked between syncs: what
// a provider opens (internal/secret/provider).
type Mirror interface {
	Source
	// Refresh syncs again when the source changed, and reports whether it did.
	Refresh(ctx context.Context) (bool, error)
	// Lock forgets the keys.
	Lock()
	// Skipped is the items of the last sync that could not be read; they keep their names and rules
	// until they can.
	Skipped() []Skipped
}

// Skipped is an item of a mirrored source that could not be read, and why. It is left out of List,
// Search and Resolve; the rest of the source still is.
type Skipped struct {
	ID  string
	Err error
}

// The two failures of a mirrored source a caller tells apart from the rest: its keys did not open
// (a wrong master password), or its server refused the credentials. A provider's errors wrap them.
var (
	ErrSourceLocked   = errors.New("locked")
	ErrSourceRejected = errors.New("refused")
)

// MatchItem reports whether query finds item: a case-insensitive substring of its name, of one of
// its destinations' hosts, or of one of its field names. The empty query finds everything.
func MatchItem(item Item, query string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return true
	}
	if strings.Contains(strings.ToLower(item.Name), q) {
		return true
	}
	for _, d := range item.Destinations {
		if strings.Contains(strings.ToLower(d.Host), q) {
			return true
		}
	}
	for _, f := range item.Fields {
		if strings.Contains(strings.ToLower(f), q) {
			return true
		}
	}
	return false
}

// Sources is a set of sources by name, so a reference reaches the source it names.
type Sources struct {
	byName map[string]Source
}

// NewSources builds the set, refusing two sources of one name: a reference must reach exactly one.
func NewSources(srcs ...Source) (*Sources, error) {
	s := &Sources{byName: make(map[string]Source, len(srcs))}
	for _, src := range srcs {
		name := src.Name()
		if !validSourceName(name) {
			return nil, fmt.Errorf("source name %q: want lower-case letters, digits and hyphens", name)
		}
		if _, dup := s.byName[name]; dup {
			return nil, fmt.Errorf("two sources named %q", name)
		}
		s.byName[name] = src
	}
	return s, nil
}

// Source returns the source a reference names.
func (s *Sources) Source(name string) (Source, bool) {
	src, ok := s.byName[name]
	return src, ok
}

// Resolve resolves ref in the source it names.
func (s *Sources) Resolve(ctx context.Context, ref Ref) (Material, error) {
	src, ok := s.byName[ref.Source]
	if !ok {
		return nil, fmt.Errorf("secret %s: no source %q: %w", ref, ref.Source, ErrNotFound)
	}
	return src.Resolve(ctx, ref)
}

// SourceResolver adapts a reference in a source to the Injector's Resolver, so material from any
// source rides a Binding unchanged: SetResolver(binding.Secret, SourceResolver(src, ref)). Each
// Value resolves anew and reduces the material with HeaderValue.
func SourceResolver(src Source, ref Ref) Resolver {
	return sourceResolver{src: src, ref: ref}
}

type sourceResolver struct {
	src Source
	ref Ref
}

func (r sourceResolver) Value(ctx context.Context) ([]byte, error) {
	if r.ref.Source != r.src.Name() {
		return nil, fmt.Errorf("secret %s: source %q cannot resolve it: %w", r.ref, r.src.Name(), ErrNotFound)
	}
	m, err := r.src.Resolve(ctx, r.ref)
	if err != nil {
		return nil, fmt.Errorf("secret %s: %w", r.ref, err)
	}
	v, err := HeaderValue(m)
	if err != nil {
		return nil, fmt.Errorf("secret %s: %w", r.ref, err)
	}
	return v, nil
}

// HeaderValue is the single value material puts into an HTTP header: a Token as it is, a Login as
// Basic credentials (base64 of "username:password", for a Binding with Prefix "Basic "). An SSH
// key has no header form and is ErrWrongMaterial.
func HeaderValue(m Material) ([]byte, error) {
	switch m := m.(type) {
	case Token:
		return m.Value, nil
	case Login:
		raw := make([]byte, 0, len(m.Username)+1+len(m.Password))
		raw = append(append(append(raw, m.Username...), ':'), m.Password...)
		out := make([]byte, base64.StdEncoding.EncodedLen(len(raw)))
		base64.StdEncoding.Encode(out, raw)
		clear(raw)
		return out, nil
	default:
		return nil, fmt.Errorf("%T in an HTTP header: %w", m, ErrWrongMaterial)
	}
}

// VaultSourceName is the reference prefix of nocturn's own vault.
const VaultSourceName = "vault"

// NewVaultSource exposes a resolution store as a Source named "vault": every entry is an
// ItemValue whose item is its name. The vault is flat, so a name's slash reads as item/field and
// the source joins them back; "vault:ext:home@api.example.com/token" resolves the entry of that
// whole name. It reads the same bytes the Injector's default resolver reads and adds no behaviour
// to the vault.
func NewVaultSource(store *Store) Source {
	return vaultSource{store: store}
}

type vaultSource struct {
	store *Store
}

func (vaultSource) Name() string { return VaultSourceName }

func (v vaultSource) List(context.Context) ([]Item, error) {
	names := v.store.Names()
	items := make([]Item, 0, len(names))
	for _, name := range names {
		items = append(items, Item{Ref: vaultRef(name), Name: name, Type: ItemValue})
	}
	return items, nil
}

func (v vaultSource) Search(ctx context.Context, query string) ([]Item, error) {
	items, err := v.List(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(items, func(it Item) bool { return !MatchItem(it, query) }), nil
}

func (v vaultSource) Resolve(_ context.Context, ref Ref) (Material, error) {
	if ref.Source != VaultSourceName {
		return nil, fmt.Errorf("secret %s: not a vault reference: %w", ref, ErrNotFound)
	}
	name := ref.Item
	if ref.Field != "" {
		name += "/" + ref.Field
	}
	value, ok := v.store.value(name)
	if !ok {
		return nil, fmt.Errorf("secret %q: %w", name, ErrNotFound)
	}
	return Token{Value: value}, nil
}

// vaultRef is the reference of a vault entry, split where ParseRef splits it, so the reference a
// listing shows and the one ParseRef reads back from its String are equal.
func vaultRef(name string) Ref {
	item, field, _ := strings.Cut(name, "/")
	return Ref{Source: VaultSourceName, Item: item, Field: field}
}
