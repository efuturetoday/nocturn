package bitwarden

import (
	"cmp"
	"crypto/rsa"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/efuturetoday/nocturn/internal/secret"
)

// Bitwarden's cipher types. Cards (3), identities (4) and any type added later are not material
// for anything nocturn does, and are left out without a word.
const (
	cipherLogin      = 1
	cipherSecureNote = 2
	cipherSSHKey     = 5
)

// Custom field types that carry a value of their own. Booleans (2) and linked fields (3, a pointer
// at the username or password) are not offered as fields.
const (
	fieldText   = 0
	fieldHidden = 1
)

// URI match types whose "URI" is not an address: a regular expression, and "never".
const (
	uriMatchRegex = 4
	uriMatchNever = 5
)

// build reduces a sync to the configured collection: it opens the organisation keys it needs,
// finds the collection by id or decrypted name, and indexes the collection's live items.
func (c *Client) build(resp syncResponse, rev int64, priv *rsa.PrivateKey) (*state, error) {
	org, key, collectionID, err := c.findCollection(resp, priv)
	if err != nil {
		return nil, err
	}
	st := &state{revision: rev, orgKey: key, ciphers: make(map[string]syncCipher)}
	for _, ci := range resp.Ciphers {
		if ci.OrganizationID != org.ID || ci.DeletedDate != "" || !slices.Contains(ci.CollectionIDs, collectionID) {
			continue
		}
		var typ secret.ItemType
		switch ci.Type {
		case cipherLogin:
			typ = secret.ItemLogin
		case cipherSecureNote:
			typ = secret.ItemNote
		case cipherSSHKey:
			typ = secret.ItemSSHKey
		default:
			continue
		}
		item, err := c.describe(key, ci, typ)
		if err != nil {
			st.skipped = append(st.skipped, Skipped{ID: ci.ID, Err: err})
			c.log.Warn("bitwarden item left out", "source", c.name, "item", ci.ID, "err", err)
			continue
		}
		st.items = append(st.items, item)
		st.ciphers[ci.ID] = ci
	}
	slices.SortFunc(st.items, func(a, b secret.Item) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.Ref.Item, b.Ref.Item))
	})
	return st, nil
}

// findCollection finds the one collection Config.Collection names, by id or else by decrypted name,
// within Config.Organization when that is set, and returns its organisation and opened key.
func (c *Client) findCollection(resp syncResponse, priv *rsa.PrivateKey) (syncOrganization, symmetricKey, string, error) {
	var orgs []syncOrganization
	for _, org := range resp.Profile.Organizations {
		if c.organization == "" || org.ID == c.organization || org.Name == c.organization {
			orgs = append(orgs, org)
		}
	}
	type match struct {
		org syncOrganization
		id  string
	}
	var matches []match
	for _, org := range orgs {
		for _, col := range resp.Collections {
			if col.OrganizationID == org.ID && col.ID == c.collection {
				matches = append(matches, match{org, col.ID})
			}
		}
	}
	if len(matches) == 0 {
		for _, org := range orgs {
			key, err := orgKey(priv, org.Key)
			if err != nil {
				return syncOrganization{}, symmetricKey{}, "", fmt.Errorf("organisation %s: %w", org.ID, err)
			}
			for _, col := range resp.Collections {
				if col.OrganizationID != org.ID {
					continue
				}
				name, err := key.decryptString(col.Name)
				if err != nil {
					key.wipe()
					return syncOrganization{}, symmetricKey{}, "", fmt.Errorf("collection %s: name: %w", col.ID, err)
				}
				if string(name) == c.collection {
					matches = append(matches, match{org, col.ID})
				}
			}
			key.wipe()
		}
	}
	switch len(matches) {
	case 0:
		return syncOrganization{}, symmetricKey{}, "", fmt.Errorf("collection %q is not visible to this account: %w", c.collection, ErrNotFound)
	case 1:
	default:
		return syncOrganization{}, symmetricKey{}, "", errAmbiguous("collection", c.collection)
	}
	m := matches[0]
	key, err := orgKey(priv, m.org.Key)
	if err != nil {
		return syncOrganization{}, symmetricKey{}, "", fmt.Errorf("organisation %s: %w", m.org.ID, err)
	}
	return m.org, key, m.id, nil
}

// describe decrypts what an item may show: its name, the hosts of its URIs and its field names.
func (c *Client) describe(org symmetricKey, ci syncCipher, typ secret.ItemType) (secret.Item, error) {
	key, err := itemKey(org, ci)
	if err != nil {
		return secret.Item{}, err
	}
	defer key.wipe()
	name, err := key.decryptString(ci.Name)
	if err != nil {
		return secret.Item{}, fmt.Errorf("name: %w", err)
	}
	item := secret.Item{
		Ref:  secret.Ref{Source: c.name, Item: ci.ID},
		Name: string(name),
		Type: typ,
	}
	if ci.Login != nil {
		for _, u := range ci.Login.URIs {
			raw, err := key.decryptString(u.URI)
			if err != nil {
				return secret.Item{}, fmt.Errorf("URI: %w", err)
			}
			if d, ok := destinationOf(string(raw), u.Match); ok && !slices.Contains(item.Destinations, d) {
				item.Destinations = append(item.Destinations, d)
			}
		}
	}
	for _, f := range ci.Fields {
		if f.Type != fieldText && f.Type != fieldHidden {
			continue
		}
		fname, err := key.decryptString(f.Name)
		if err != nil {
			return secret.Item{}, fmt.Errorf("field name: %w", err)
		}
		n := string(fname)
		if n != "" && !slices.Contains(item.Fields, n) {
			item.Fields = append(item.Fields, n)
		}
		if typ != secret.ItemSSHKey || n != secret.SSHHostField || f.Type != fieldText {
			continue
		}
		// An SSH key item has no URIs to name its hosts with; its host field does, and a host is not
		// secret. Only a text field: one hidden on purpose is not read when listing.
		hosts, err := key.decryptString(f.Value)
		if err != nil {
			return secret.Item{}, fmt.Errorf("field %q: %w", n, err)
		}
		for _, h := range strings.FieldsFunc(string(hosts), func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\t' }) {
			if d, ok := sshDestinationOf(h); ok && !slices.Contains(item.Destinations, d) {
				item.Destinations = append(item.Destinations, d)
			}
		}
	}
	return item, nil
}

// sshDestinationOf reads one value of an SSH key's host field: "admin@fw.example",
// "fw.example:2222" or an ssh:// URI. Anything with another scheme names no SSH destination.
func sshDestinationOf(raw string) (secret.Destination, bool) {
	d, ok := destinationOf(raw, nil)
	if !ok || (d.Scheme != "" && d.Scheme != "ssh") {
		return secret.Destination{}, false
	}
	d.Scheme = "ssh"
	return d, true
}

// destinationOf reads the exact host an item's URI names. It never widens a host to its base
// domain, whatever match type the item sets: for a household whose services share one domain, the
// base domain is every service. A URI without a scheme is a host as it stands; only http, https and
// ssh name a network destination; a regular expression or a "never" URI names none. The login of an
// ssh URI is kept, as an SSH key's user there.
func destinationOf(raw string, match *int) (secret.Destination, bool) {
	if match != nil && (*match == uriMatchRegex || *match == uriMatchNever) {
		return secret.Destination{}, false
	}
	s := strings.TrimSpace(raw)
	if s == "" {
		return secret.Destination{}, false
	}
	if !strings.Contains(s, "://") {
		s = "//" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return secret.Destination{}, false
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "", "http", "https", "ssh":
	default:
		return secret.Destination{}, false
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "" || strings.ContainsAny(host, "*/ ") {
		return secret.Destination{}, false
	}
	d := secret.Destination{Scheme: scheme, Host: host, Port: u.Port()}
	if (scheme == "ssh" || scheme == "") && u.User != nil {
		d.User = u.User.Username() // the login; a password in a URI is never read
	}
	return d, true
}

// material decrypts what Resolve hands out, under the item's key.
func material(key symmetricKey, ci syncCipher, field string) (secret.Material, error) {
	if field != "" {
		var value []byte
		found := 0
		for _, f := range ci.Fields {
			if f.Type != fieldText && f.Type != fieldHidden {
				continue
			}
			name, err := key.decryptString(f.Name)
			if err != nil {
				return nil, fmt.Errorf("field name: %w", err)
			}
			if string(name) != field {
				continue
			}
			if found++; found > 1 {
				clear(value)
				return nil, errAmbiguous("field", field)
			}
			if value, err = key.decryptString(f.Value); err != nil {
				return nil, fmt.Errorf("field %q: %w", field, err)
			}
		}
		if found == 0 {
			return nil, fmt.Errorf("no field %q: %w", field, ErrNotFound)
		}
		return secret.Token{Value: value}, nil
	}
	switch ci.Type {
	case cipherLogin:
		if ci.Login == nil {
			return nil, fmt.Errorf("login without login data: %w", ErrMalformed)
		}
		user, err := key.decryptString(ci.Login.Username)
		if err != nil {
			return nil, fmt.Errorf("username: %w", err)
		}
		pw, err := key.decryptString(ci.Login.Password)
		if err != nil {
			return nil, fmt.Errorf("password: %w", err)
		}
		totp, err := key.decryptString(ci.Login.TOTP)
		if err != nil {
			clear(pw)
			return nil, fmt.Errorf("TOTP: %w", err)
		}
		return secret.Login{Username: string(user), Password: pw, TOTP: totp}, nil
	case cipherSSHKey:
		if ci.SSHKey == nil {
			return nil, fmt.Errorf("SSH key without key data: %w", ErrMalformed)
		}
		priv, err := key.decryptString(ci.SSHKey.PrivateKey)
		if err != nil {
			return nil, fmt.Errorf("private key: %w", err)
		}
		pub, err := key.decryptString(ci.SSHKey.PublicKey)
		if err != nil {
			clear(priv)
			return nil, fmt.Errorf("public key: %w", err)
		}
		fp, err := key.decryptString(ci.SSHKey.KeyFingerprint)
		if err != nil {
			clear(priv)
			return nil, fmt.Errorf("fingerprint: %w", err)
		}
		return secret.SSHKey{PrivateKey: priv, PublicKey: string(pub), Fingerprint: string(fp)}, nil
	default:
		return nil, fmt.Errorf("a note's material is in its fields; name one: %w", secret.ErrWrongMaterial)
	}
}
