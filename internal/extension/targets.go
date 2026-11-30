package extension

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	netmail "net/mail"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/permtree"
)

// maxTargetBytes caps one target. A target is shown in an approval and stored in a rule, so a value
// longer than any address, host or path a person reads is not one.
const maxTargetBytes = 1024

// ErrNoTarget is the refusal of a call whose mapped arguments do not yield targets the permission tree
// can decide: an argument missing that the tool requires, one that is not a string or a list of
// strings, one its type cannot read, or no target at all. Such a call is never let through as if it
// had no target; it wraps gate.ErrDenied, as every refusal does.
var ErrNoTarget = fmt.Errorf("no target the permission tree can decide: %w", gate.ErrDenied)

// Target is a foreign tool's target mapping: which of its arguments name what it acts on, and what
// kind of thing that is. A plugin declares it per tool in plugin.json; an MCP server's publisher per
// tool name in manifest.json ("targets"), and the owner in mcp.json, which wins.
//
// Args are JSON pointers (RFC 6901) into the call's arguments. Each may point at a string or at an
// array of strings, and every value found is a target: "/to" and "/cc" of a mail make one target per
// recipient, and the permission tree lets the call through only when every one of them passes.
type Target struct {
	Type permtree.TargetType `json:"type"`
	Args []string            `json:"args"`
}

// Mapped reports whether t maps anything: the zero Target is a tool without a mapping, whose node in
// the permission tree has no targets and whose Allow is a blank cheque.
func (t Target) Mapped() bool { return t.Type != "" }

// Validate refuses a mapping that could not be applied: a type that is none of the four, no argument,
// or an argument that is not a JSON pointer into the arguments object.
func (t Target) Validate() error {
	if t.Type == "" {
		return errors.New("target: no type (want host, path, address or glob)")
	}
	if err := t.Type.Validate(); err != nil {
		return fmt.Errorf("target: %w", err)
	}
	if len(t.Args) == 0 {
		return errors.New("target: no args (want JSON pointers such as \"/to\")")
	}
	seen := map[string]bool{}
	for _, p := range t.Args {
		if _, err := pointer(p); err != nil {
			return fmt.Errorf("target: %w", err)
		}
		if seen[p] {
			return fmt.Errorf("target: arg %q given twice", p)
		}
		seen[p] = true
	}
	return nil
}

// Check extracts every target of a call and puts each to the gate under the calling tool's own name
// (gate.Action{Kind: tool, Target: …}), before anything is sent: the permission tree decides each
// against the target patterns under the tool's node. It returns the arguments to send, re-encoded from
// what was read, so the receiver gets exactly what was checked; a call whose targets cannot be read is
// refused (ErrNoTarget).
func (t Target) Check(ctx context.Context, tool string, args []byte, schema json.RawMessage) (json.RawMessage, error) {
	targets, canonical, err := t.Extract(args, schema)
	if err != nil {
		return nil, err
	}
	for _, target := range targets {
		if err := gate.Check(ctx, gate.Action{Tool: tool, Kind: tool, Target: target}); err != nil {
			return nil, err
		}
	}
	return canonical, nil
}

// Extract reads every target out of a call's arguments, each in the form its type is matched in (a
// host lowercased and taken from a URL, a bare address, a clean path), without repeats, and returns
// the arguments re-encoded from what was read.
//
// schema is the tool's input schema. It decides one thing only: a mapped argument the call leaves out
// (or sends as null) passes when the schema declares it and does not require it — a mail without cc.
// Every other argument that is missing refuses the call, and so does one that is not a string or a
// list of strings, a value its type cannot read, and a call that yields no target at all.
func (t Target) Extract(args []byte, schema json.RawMessage) ([]string, json.RawMessage, error) {
	if !t.Mapped() {
		return nil, nil, errors.New("target: the tool has no target mapping")
	}
	if len(bytes.TrimSpace(args)) == 0 {
		args = []byte("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(args))
	dec.UseNumber()
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return nil, nil, fmt.Errorf("%w: the arguments are not JSON", ErrNoTarget)
	}
	if dec.More() {
		return nil, nil, fmt.Errorf("%w: the arguments carry trailing data", ErrNoTarget)
	}
	root := parseSchema(schema)
	var out []string
	for _, p := range t.Args {
		values, err := lookup(doc, p, root)
		if err != nil {
			return nil, nil, fmt.Errorf("%w: argument %s %v", ErrNoTarget, p, err)
		}
		for _, v := range values {
			target, err := readTarget(t.Type, v)
			if err != nil {
				return nil, nil, fmt.Errorf("%w: argument %s: %v", ErrNoTarget, p, err)
			}
			if !slices.Contains(out, target) {
				out = append(out, target)
			}
		}
	}
	if len(out) == 0 {
		return nil, nil, fmt.Errorf("%w: none of %s names one", ErrNoTarget, strings.Join(t.Args, ", "))
	}
	canonical, err := json.Marshal(doc)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrNoTarget, err)
	}
	return out, canonical, nil
}

// pointer splits a JSON pointer into its unescaped segments. The whole document ("") is not a target.
func pointer(p string) ([]string, error) {
	if p == "" || p[0] != '/' {
		return nil, fmt.Errorf("arg %q is not a JSON pointer (want \"/name\")", p)
	}
	segs := strings.Split(p[1:], "/")
	for i, s := range segs {
		if s == "" {
			return nil, fmt.Errorf("arg %q has an empty segment", p)
		}
		// RFC 6901: "~1" is "/", "~0" is "~", in that order; any other "~" is malformed.
		for j := 0; j < len(s); j++ {
			if s[j] != '~' {
				continue
			}
			if j+1 >= len(s) || (s[j+1] != '0' && s[j+1] != '1') {
				return nil, fmt.Errorf("arg %q has a bad escape", p)
			}
			j++
		}
		segs[i] = strings.ReplaceAll(strings.ReplaceAll(s, "~1", "/"), "~0", "~")
	}
	return segs, nil
}

// lookup resolves one pointer in the arguments to the strings it names: one for a string, one per
// element for an array of strings, none for an argument left out where the schema lets it be.
func lookup(doc any, p string, root *schemaNode) ([]string, error) {
	segs, err := pointer(p)
	if err != nil {
		return nil, err
	}
	cur, node := doc, root
	for i, seg := range segs {
		switch v := cur.(type) {
		case map[string]any:
			next, ok := v[seg]
			if !ok || next == nil {
				if node.optional(seg) {
					return nil, nil
				}
				return nil, errors.New("is missing, and the tool's schema does not declare it optional")
			}
			cur, node = next, node.property(seg)
		case []any:
			n, err := strconv.Atoi(seg)
			if err != nil || n < 0 || n >= len(v) || strconv.Itoa(n) != seg {
				return nil, fmt.Errorf("has no element %q", strings.Join(segs[:i+1], "/"))
			}
			cur, node = v[n], node.element()
		default:
			return nil, errors.New("runs through a value that is neither an object nor an array")
		}
	}
	switch v := cur.(type) {
	case string:
		return []string{v}, nil
	case []any:
		out := make([]string, 0, len(v))
		for _, e := range v {
			s, ok := e.(string)
			if !ok {
				return nil, errors.New("is a list with an element that is not a string")
			}
			out = append(out, s)
		}
		return out, nil
	default:
		return nil, errors.New("is neither a string nor a list of strings")
	}
}

// readTarget reads one value as a target of its type, in the form the type's matcher compares. What it
// cannot read with certainty it refuses: the receiver reads the raw value, so a value two parsers
// could read differently is one the gate would decide about something else.
func readTarget(t permtree.TargetType, v string) (string, error) {
	if v == "" {
		return "", errors.New("is empty")
	}
	if len(v) > maxTargetBytes {
		return "", fmt.Errorf("is longer than %d bytes", maxTargetBytes)
	}
	if strings.ContainsFunc(v, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return "", errors.New("contains a control character")
	}
	switch t {
	case permtree.Host:
		return readHost(v)
	case permtree.Address:
		// A bare address only: a display name, a list or a header smuggled after it are each a value
		// another mail parser may read as a different recipient than the one asked about.
		a, err := netmail.ParseAddress(v)
		if err != nil || a.Address != v || a.Name != "" || !strings.Contains(v, "@") {
			return "", fmt.Errorf("%q is not a bare mail address", v)
		}
		return v, nil
	case permtree.Path:
		if slices.Contains(strings.Split(v, "/"), "..") {
			return "", fmt.Errorf("%q climbs out with ..", v)
		}
		return path.Clean(v), nil
	case permtree.Glob:
		return v, nil
	default:
		return "", fmt.Errorf("unknown target type %q", t)
	}
}

// readHost reads a host from a URL ("https://api.example.com/x" → "api.example.com") or a bare host
// with an optional port, lowercased. Userinfo, backslashes and spaces are refused: they are where URL
// parsers disagree about which host a string names.
func readHost(v string) (string, error) {
	if strings.ContainsAny(v, `\ `) {
		return "", fmt.Errorf("%q is not a host or URL", v)
	}
	raw := v
	if !strings.Contains(v, "://") {
		raw = "//" + v
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Hostname() == "" {
		return "", fmt.Errorf("%q is not a host or URL", v)
	}
	if !strings.Contains(v, "://") && (u.Host != v || u.Path != "" || u.RawQuery != "" || u.Fragment != "") {
		return "", fmt.Errorf("%q is not a host (a URL needs its scheme)", v)
	}
	return strings.ToLower(u.Host), nil
}

// schemaNode is the part of a JSON Schema the targets read: what an object declares and requires,
// what an array holds, the format of a string, and alternatives. Anything else is ignored.
type schemaNode struct {
	Type       json.RawMessage        `json:"type"`
	Format     string                 `json:"format"`
	Properties map[string]*schemaNode `json:"properties"`
	Required   []string               `json:"required"`
	Items      *schemaNode            `json:"items"`
	AnyOf      []*schemaNode          `json:"anyOf"`
	OneOf      []*schemaNode          `json:"oneOf"`
}

// parseSchema reads a tool's input schema; one that does not parse declares nothing, so every missing
// argument is refused.
func parseSchema(raw json.RawMessage) *schemaNode {
	var n schemaNode
	if len(raw) == 0 || json.Unmarshal(raw, &n) != nil {
		return nil
	}
	return &n
}

// alternatives is the node and every alternative it offers.
func (n *schemaNode) alternatives() []*schemaNode {
	if n == nil {
		return nil
	}
	return append(append([]*schemaNode{n}, n.AnyOf...), n.OneOf...)
}

// property is the schema of one property, nil when no alternative declares it.
func (n *schemaNode) property(name string) *schemaNode {
	for _, a := range n.alternatives() {
		if p, ok := a.Properties[name]; ok && p != nil {
			return p
		}
	}
	return nil
}

// optional reports whether the object n describes declares name without requiring it.
func (n *schemaNode) optional(name string) bool {
	for _, a := range n.alternatives() {
		if _, ok := a.Properties[name]; ok {
			return !slices.Contains(a.Required, name)
		}
	}
	return false
}

// element is the schema of an array's elements.
func (n *schemaNode) element() *schemaNode {
	for _, a := range n.alternatives() {
		if a.Items != nil {
			return a.Items
		}
	}
	return nil
}

// types lists the JSON types the node allows, alternatives included.
func (n *schemaNode) types() []string {
	var out []string
	for _, a := range n.alternatives() {
		var one string
		var many []string
		switch {
		case json.Unmarshal(a.Type, &one) == nil:
			out = append(out, one)
		case json.Unmarshal(a.Type, &many) == nil:
			out = append(out, many...)
		}
	}
	return out
}

// stringish reports whether a value of the node is a string or an array of strings, the two shapes a
// target argument may have.
func (n *schemaNode) stringish() bool {
	for _, a := range n.alternatives() {
		ts := a.types()
		if slices.Contains(ts, "string") {
			return true
		}
		if slices.Contains(ts, "array") {
			if e := a.element(); e != nil && slices.Contains(e.types(), "string") {
				return true
			}
		}
	}
	return false
}

// format is the string format the node or its array's elements declare.
func (n *schemaNode) format() string {
	for _, a := range n.alternatives() {
		if a.Format != "" {
			return a.Format
		}
		if e := a.element(); e != nil && e.Format != "" {
			return e.Format
		}
	}
	return ""
}

// proposalDepth bounds how deep Propose looks into nested objects.
const proposalDepth = 3

// proposalOrder is which type a proposal takes when a schema suggests several: whom a call reaches
// before where it goes before what it touches.
var proposalOrder = []permtree.TargetType{permtree.Address, permtree.Host, permtree.Path}

// Propose reads a target mapping off a tool's input schema, for a tool that has none: the string
// arguments whose format says what they are (email; uri, url, iri, hostname) or whose name does (to,
// cc, bcc, recipient, recipients; url, uri, host, hostname; path, file, filepath). Where a schema
// suggests several types, the one nearest to whom a call reaches wins. ok is false when nothing in
// the schema looks like a target.
//
// A proposal is never applied: it is shown beside the tool (the server's or plugin's view) for the
// owner to accept, and until a mapping is accepted the tool stays a node without targets.
func Propose(schema json.RawMessage) (Target, bool) {
	root := parseSchema(schema)
	found := map[permtree.TargetType][]string{}
	var walk func(n *schemaNode, prefix string, depth int)
	walk = func(n *schemaNode, prefix string, depth int) {
		for _, a := range n.alternatives() {
			for name, p := range a.Properties {
				if p == nil {
					continue
				}
				ptr := prefix + "/" + strings.ReplaceAll(strings.ReplaceAll(name, "~", "~0"), "/", "~1")
				if t, ok := proposedType(name, p); ok && !slices.Contains(found[t], ptr) {
					found[t] = append(found[t], ptr)
				}
				if depth < proposalDepth && len(p.Properties) > 0 {
					walk(p, ptr, depth+1)
				}
			}
		}
	}
	walk(root, "", 1)
	for _, t := range proposalOrder {
		if args := found[t]; len(args) > 0 {
			slices.Sort(args)
			return Target{Type: t, Args: args}, true
		}
	}
	return Target{}, false
}

// proposedType is the target type a property's format or name suggests, when it is a string or a list
// of strings.
func proposedType(name string, p *schemaNode) (permtree.TargetType, bool) {
	if !p.stringish() {
		return "", false
	}
	switch strings.ToLower(p.format()) {
	case "email", "idn-email":
		return permtree.Address, true
	case "uri", "url", "iri", "hostname", "idn-hostname":
		return permtree.Host, true
	}
	switch strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(name)) {
	case "to", "cc", "bcc", "recipient", "recipients":
		return permtree.Address, true
	case "url", "uri", "host", "hostname":
		return permtree.Host, true
	case "path", "file", "filepath":
		return permtree.Path, true
	}
	return "", false
}
