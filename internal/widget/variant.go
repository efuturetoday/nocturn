package widget

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
)

// Variant is one choice out of a registry, written as an object with exactly one key, the kind's name,
// whose value is that kind's configuration: {"interval": {"every": "15m"}}. Views, controls, refreshes,
// conditions and actions are all variants, so a new kind of any of them is a new name in its registry
// and changes neither the wire nor the engine.
type Variant struct {
	Kind   string
	Config json.RawMessage
}

// MarshalJSON writes the one-key object.
func (v Variant) MarshalJSON() ([]byte, error) {
	if v.Kind == "" {
		return []byte("null"), nil
	}
	cfg := v.Config
	if len(bytes.TrimSpace(cfg)) == 0 {
		cfg = json.RawMessage("{}")
	}
	return json.Marshal(map[string]json.RawMessage{v.Kind: cfg})
}

// UnmarshalJSON reads the one-key object and refuses anything else.
func (v *Variant) UnmarshalJSON(b []byte) error {
	if bytes.Equal(bytes.TrimSpace(b), []byte("null")) {
		*v = Variant{}
		return nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return fmt.Errorf("want an object with one key naming the kind: %w", err)
	}
	if len(m) != 1 {
		return fmt.Errorf("want an object with exactly one key naming the kind, got %d", len(m))
	}
	for k, c := range m {
		*v = Variant{Kind: k, Config: c}
	}
	return nil
}

// Of is a variant of kind with cfg as its configuration, marshalled.
func Of(kind string, cfg any) Variant {
	b, err := json.Marshal(cfg)
	if err != nil {
		panic(fmt.Sprintf("widget: variant %s: %v", kind, err)) // only ever called with plain structs
	}
	return Variant{Kind: kind, Config: b}
}

// Registry is the kinds of one extension point by name: each turns its configuration into the
// implementation. The engine asks a registry and never switches over kinds.
type Registry[T any] struct {
	what  string
	kinds map[string]func(json.RawMessage) (T, error)
}

// NewRegistry is an empty registry of what (a word for errors: "view", "control").
func NewRegistry[T any](what string) *Registry[T] {
	return &Registry[T]{what: what, kinds: map[string]func(json.RawMessage) (T, error){}}
}

// Register adds a kind. Registering a name twice is a programming error and panics, so it fails
// the first test that builds the registry.
func (r *Registry[T]) Register(kind string, build func(json.RawMessage) (T, error)) {
	if _, dup := r.kinds[kind]; dup || kind == "" {
		panic(fmt.Sprintf("widget: %s kind %q registered twice or empty", r.what, kind))
	}
	r.kinds[kind] = build
}

// Build turns a variant into its implementation, refusing an unknown kind and a configuration its
// kind refuses.
func (r *Registry[T]) Build(v Variant) (T, error) {
	var zero T
	if v.Kind == "" {
		return zero, fmt.Errorf("no %s given", r.what)
	}
	build, ok := r.kinds[v.Kind]
	if !ok {
		return zero, fmt.Errorf("unknown %s %q (known: %v)", r.what, v.Kind, r.Kinds())
	}
	cfg := v.Config
	if len(bytes.TrimSpace(cfg)) == 0 || bytes.Equal(bytes.TrimSpace(cfg), []byte("null")) {
		cfg = json.RawMessage("{}")
	}
	t, err := build(cfg)
	if err != nil {
		return zero, fmt.Errorf("%s %q: %w", r.what, v.Kind, err)
	}
	return t, nil
}

// Kinds lists the registered names, sorted.
func (r *Registry[T]) Kinds() []string { return slices.Sorted(maps.Keys(r.kinds)) }

// strict decodes a kind's configuration, refusing fields the kind does not know: a typo in a
// manifest is an error at load, never a setting silently ignored.
func strict(raw json.RawMessage, into any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("trailing data after the configuration")
	}
	return nil
}

// configOf is a registration helper: decode strictly into C, then let check build the kind.
func configOf[C any, T any](check func(C) (T, error)) func(json.RawMessage) (T, error) {
	return func(raw json.RawMessage) (T, error) {
		var c C
		if err := strict(raw, &c); err != nil {
			var zero T
			return zero, err
		}
		return check(c)
	}
}
