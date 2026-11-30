package secret

import (
	"context"
	"fmt"
	"net/textproto"
	"slices"
	"strings"

	"github.com/efuturetoday/nocturn/internal/kinds"
)

// This file is the http consumer of a source's material (ADR-28): how an item becomes the one header
// a request carries it in. Which holder may use it, and to which host, is the permission tree's; this
// only answers where the value goes.

// UseKind is the gate Kind of putting a secret into a request: a tool call naming it (http_read's
// "as") asks the permission tree with the secret's alias and the request's host, in the column of
// whoever the call is for.
const UseKind = "secret"

// UseSpec registers UseKind. A secret is asked for wherever somebody could answer, and never by
// voice: nothing a speaker hears may spend a credential. Its target is the alias and the host
// together, decided by the secret's node, so the Kind has no target type of its own.
var UseSpec = kinds.Spec{Kind: UseKind, Attended: kinds.Ask, Unattended: kinds.Ask}

type namedKey struct{}

// WithNamed is ctx naming the secret a tool's own check is about (a command that would log in with
// it), so the approval shows it beside the question. The tool sets it after finding the alias among
// the secret nodes: it is a node's name, never the model's words.
func WithNamed(ctx context.Context, alias string) context.Context {
	return context.WithValue(ctx, namedKey{}, alias)
}

// NamedOf is the secret WithNamed named, "" when none.
func NamedOf(ctx context.Context) string {
	a, _ := ctx.Value(namedKey{}).(string)
	return a
}

// HeaderField is the custom field an item names its header with: "X-API-Key", or a header and a
// prefix, "Authorization: Token". The value is then the item's TokenField, or a login's password.
const HeaderField = "header"

// TokenField is the custom field that holds an item's token when the item is not a login.
const TokenField = "token"

// Placed is material reduced to the one header it rides in, host-side, at the moment of use. Known
// are the values the leak scanner learns from it, so a response that echoes one is redacted.
type Placed struct {
	Header string
	Value  string
	Known  [][]byte
}

// Place resolves item in src into its header:
//
//   - a HeaderField names the header (and a prefix after a colon); the value is the TokenField, or
//     a login's password;
//   - a login with a username is Basic credentials, one without is a Bearer token of its password;
//   - an item with a TokenField is a Bearer token of it;
//   - a note with exactly one custom field puts that field's value into a header of its name
//     ("X-API-Key");
//   - a value (an entry of nocturn's own vault) is a Bearer token.
//
// An SSH key has no header, and an item none of these fit is ErrWrongMaterial.
func Place(ctx context.Context, src Source, item Item) (Placed, error) {
	field := func(name string) ([]byte, error) {
		m, err := src.Resolve(ctx, Ref{Source: item.Ref.Source, Item: item.Ref.Item, Field: name})
		if err != nil {
			return nil, err
		}
		t, ok := m.(Token)
		if !ok {
			return nil, fmt.Errorf("field %q: %w", name, ErrWrongMaterial)
		}
		return t.Value, nil
	}
	has := func(name string) bool { return slices.Contains(item.Fields, name) }

	if has(HeaderField) {
		spec, err := field(HeaderField)
		if err != nil {
			return Placed{}, err
		}
		header, prefix, err := parseHeaderSpec(string(spec))
		if err != nil {
			return Placed{}, err
		}
		value, err := itemValue(ctx, src, item, has(TokenField), field)
		if err != nil {
			return Placed{}, err
		}
		return Placed{Header: header, Value: prefix + string(value), Known: [][]byte{value}}, nil
	}
	switch item.Type {
	case ItemLogin:
		m, err := src.Resolve(ctx, item.Ref)
		if err != nil {
			return Placed{}, err
		}
		l, ok := m.(Login)
		if !ok || len(l.Password) == 0 {
			return Placed{}, fmt.Errorf("%s: a login without a password: %w", item.Ref, ErrWrongMaterial)
		}
		if l.Username == "" {
			return Placed{Header: "Authorization", Value: "Bearer " + string(l.Password), Known: [][]byte{l.Password}}, nil
		}
		basic, err := HeaderValue(l)
		if err != nil {
			return Placed{}, err
		}
		return Placed{Header: "Authorization", Value: "Basic " + string(basic), Known: [][]byte{l.Password, basic}}, nil
	case ItemValue:
		m, err := src.Resolve(ctx, item.Ref)
		if err != nil {
			return Placed{}, err
		}
		t, ok := m.(Token)
		if !ok {
			return Placed{}, fmt.Errorf("%s: %w", item.Ref, ErrWrongMaterial)
		}
		return Placed{Header: "Authorization", Value: "Bearer " + string(t.Value), Known: [][]byte{t.Value}}, nil
	case ItemNote:
		if has(TokenField) {
			v, err := field(TokenField)
			if err != nil {
				return Placed{}, err
			}
			return Placed{Header: "Authorization", Value: "Bearer " + string(v), Known: [][]byte{v}}, nil
		}
		if len(item.Fields) == 1 && ValidHeaderName(item.Fields[0]) {
			v, err := field(item.Fields[0])
			if err != nil {
				return Placed{}, err
			}
			return Placed{Header: textproto.CanonicalMIMEHeaderKey(item.Fields[0]), Value: string(v), Known: [][]byte{v}}, nil
		}
	}
	return Placed{}, fmt.Errorf("%s (%s): no header fits it: %w", item.Ref, item.Type, ErrWrongMaterial)
}

// itemValue is the value a HeaderField item puts into its header: its TokenField, or a login's
// password.
func itemValue(ctx context.Context, src Source, item Item, hasToken bool, field func(string) ([]byte, error)) ([]byte, error) {
	if hasToken {
		return field(TokenField)
	}
	m, err := src.Resolve(ctx, item.Ref)
	if err != nil {
		return nil, err
	}
	switch m := m.(type) {
	case Login:
		if len(m.Password) > 0 {
			return m.Password, nil
		}
	case Token:
		return m.Value, nil
	}
	return nil, fmt.Errorf("%s: a %q field and no %q field or password: %w", item.Ref, HeaderField, TokenField, ErrWrongMaterial)
}

// parseHeaderSpec reads "Name" or "Name: Prefix". A prefix is followed by one space.
func parseHeaderSpec(spec string) (header, prefix string, err error) {
	name, rest, hasPrefix := strings.Cut(strings.TrimSpace(spec), ":")
	name = strings.TrimSpace(name)
	if !ValidHeaderName(name) {
		return "", "", fmt.Errorf("field %q names no header (%q): %w", HeaderField, name, ErrWrongMaterial)
	}
	if p := strings.TrimSpace(rest); hasPrefix && p != "" {
		prefix = p + " "
	}
	return textproto.CanonicalMIMEHeaderKey(name), prefix, nil
}

// ValidHeaderName reports whether s is an HTTP header name a secret may ride in: a token of letters,
// digits and hyphens, never one the transport owns.
func ValidHeaderName(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' {
			return false
		}
	}
	switch strings.ToLower(s) {
	case "host", "content-length", "transfer-encoding", "connection", "cookie", HeaderField, TokenField:
		return false
	}
	return true
}
