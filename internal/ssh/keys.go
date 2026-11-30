package ssh

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/sshgate"
)

// This file is what an SSH key secret means, whatever store it comes from: where it logs in
// (Logins), how its material is read from a secret.Source (FromSource), and what a key must be to
// be stored (CheckStored). An adapter that plays Keys, such as the workspace's secret nodes over a
// Vaultwarden collection or nocturn's own vault, uses these and keeps no SSH rule of its own.

// Logins is where an SSH key logs in: by address (sshgate.Endpoint.Address), the users its
// destinations name there, "" where one named none.
type Logins map[string][]string

// Add makes user@host a login of the key and returns the host's address. A host that is no
// endpoint is left out (ok false).
func (l Logins) Add(user, host string) (address string, ok bool) {
	at, err := sshgate.ParseEndpoint(host)
	if err != nil {
		return "", false
	}
	address = at.Address()
	if !slices.Contains(l[address], user) {
		l[address] = append(l[address], user)
	}
	return address, true
}

// AddDestinations adds every destination of an SSH key item that is one: an ssh:// URI or one
// without a scheme (an SSH key's host field). It returns the addresses, in order.
func (l Logins) AddDestinations(dests []secret.Destination) []string {
	var out []string
	for _, d := range dests {
		if d.Scheme != "" && d.Scheme != "ssh" {
			continue
		}
		host := d.Host
		if d.Port != "" {
			host += ":" + d.Port
		}
		if addr, ok := l.Add(d.User, host); ok && !slices.Contains(out, addr) {
			out = append(out, addr)
		}
	}
	return out
}

// Pick is the user the key alias logs in as at the endpoint: the one its destination there names,
// or, of several, the one the endpoint asks for. An address that is no destination, or one where
// the key names no login, is an error the model may read.
func (l Logins) Pick(alias string, at sshgate.Endpoint) (string, error) {
	named, ok := l[at.Address()]
	if !ok {
		return "", fmt.Errorf("%s is not a destination of secret %q (secret_list names its hosts)", at.Address(), alias)
	}
	users := slices.DeleteFunc(slices.Clone(named), func(u string) bool { return u == "" })
	switch {
	case at.User != "" && slices.Contains(users, at.User):
		return at.User, nil
	case at.User != "":
		return "", fmt.Errorf("secret %q does not log in as %s at %s", alias, at.User, at.Address())
	case len(users) == 1:
		return users[0], nil
	case len(users) == 0:
		return "", fmt.Errorf("secret %q names no login at %s: its host must be written as user@%s", alias, at.Address(), at.Address())
	default:
		return "", fmt.Errorf("secret %q logs in at %s as %s: name one as user@host", alias, at.Address(), strings.Join(users, ", "))
	}
}

// FromSource resolves an SSH key item host-side: its key, and its passphrase field
// (secret.SSHPassphraseField) when the item has one. source is asked at the moment of use, so a
// locked store fails then, not when the node is built.
func FromSource(source func() (secret.Source, error), it secret.Item) func(context.Context) (Key, error) {
	passphrase := slices.Contains(it.Fields, secret.SSHPassphraseField)
	return func(ctx context.Context) (Key, error) {
		src, err := source()
		if err != nil {
			return Key{}, err
		}
		m, err := src.Resolve(ctx, it.Ref)
		if err != nil {
			return Key{}, err
		}
		var out Key
		switch k := m.(type) {
		case secret.SSHKey:
			out.PrivateKey = k.PrivateKey
		case secret.Token: // nocturn's own vault holds a key as a value
			out.PrivateKey = k.Value
		default:
			return Key{}, fmt.Errorf("%s: %w", it.Ref, secret.ErrWrongMaterial)
		}
		if passphrase {
			pm, err := src.Resolve(ctx, secret.Ref{Source: it.Ref.Source, Item: it.Ref.Item, Field: secret.SSHPassphraseField})
			if err != nil {
				return Key{}, err
			}
			if t, ok := pm.(secret.Token); ok {
				out.Passphrase = t.Value
			}
		}
		return out, nil
	}
}

// CheckStored checks an SSH key a person puts into a store with the hosts it logs in to as user:
// the key unencrypted (CheckKey), each host an endpoint. It returns the hosts as addresses.
func CheckStored(user string, hosts []string, key []byte) ([]string, error) {
	if user == "" {
		return nil, errors.New("an SSH key needs the user it logs in as")
	}
	out := make([]string, 0, len(hosts))
	for _, h := range hosts {
		at, err := sshgate.ParseEndpoint(user + "@" + h)
		if err != nil {
			return nil, fmt.Errorf("destination %q: %w", h, err)
		}
		out = append(out, at.Address())
	}
	if err := CheckKey(key); err != nil {
		return nil, err
	}
	return out, nil
}

// ErrNoRequest is an SSH key's answer to a request that would carry it in a header: it logs in with
// ssh_exec and rides no request.
var ErrNoRequest = fmt.Errorf("an SSH key logs in with %s and rides no request: %w", ExecTool, secret.ErrWrongMaterial)
