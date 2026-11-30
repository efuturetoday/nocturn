package widget

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Values are what a mapping reads out of one answer, by name: text, a number, a bool, null, or a
// list of records (an "each" binding). Views and conditions read these and nothing else.
type Values map[string]any

// The bounds of a mapping and of the answer it reads.
const (
	maxBindings    = 24
	maxFields      = 12
	maxEach        = 50
	maxAnswerBytes = 1 << 20
)

// nameRe is a binding's or a field's name: what a view or a condition names it by.
var nameRe = regexp.MustCompile(`^[a-z][a-zA-Z0-9_]{0,31}$`)

// Mapping turns a tool's answer into Values: each binding a selector (Expr), an "each" over a list,
// or a lookup of what the answer says in a table of the template's own words.
type Mapping map[string]Binding

// Binding is one named value: Expr alone; Each with the Fields every element is read into; or
// Lookup, whose key is looked up in Table (lookup.go).
type Binding struct {
	Expr   string            `json:"-"`
	Each   string            `json:"each,omitempty"`
	Fields map[string]string `json:"fields,omitempty"`
	// Max caps the elements kept (at most 50, the default).
	Max int `json:"max,omitempty"`
	// Lookup is one selector, or a list of up to four, whose values' text joined by "/" is the key
	// looked up in Table; Otherwise is the value of a key the table does not have ("" when unset).
	Lookup    Selectors         `json:"lookup,omitempty"`
	Table     map[string]string `json:"table,omitempty"`
	Otherwise string            `json:"otherwise,omitempty"`
}

// plain reports whether the binding is a selector alone.
func (b Binding) plain() bool { return b.Each == "" && len(b.Lookup) == 0 && b.Table == nil }

// MarshalJSON writes a plain selector as a string.
func (b Binding) MarshalJSON() ([]byte, error) {
	if b.plain() {
		return json.Marshal(b.Expr)
	}
	type plain Binding
	return json.Marshal(plain(b))
}

// UnmarshalJSON reads a string as a selector and an object as an "each".
func (b *Binding) UnmarshalJSON(data []byte) error {
	if t := bytes.TrimSpace(data); len(t) > 0 && t[0] == '"' {
		*b = Binding{}
		return json.Unmarshal(data, &b.Expr)
	}
	type plain Binding
	var p plain
	if err := strict(data, &p); err != nil {
		return err
	}
	*b = Binding(p)
	return nil
}

// compiled is a mapping parsed once.
type compiled struct {
	plain  map[string]Expr
	each   map[string]compiledEach
	lookup map[string]compiledLookup
}

type compiledEach struct {
	list   Expr
	fields map[string]Expr
	max    int
}

// Compile parses every selector, refusing a bad name, a bad selector, an each without fields, a
// field selector that is not relative and a selector that is: what it means would be a guess.
func (m Mapping) Compile() (compiled, error) {
	c := compiled{plain: map[string]Expr{}, each: map[string]compiledEach{}, lookup: map[string]compiledLookup{}}
	if len(m) == 0 {
		return c, errors.New("a mapping needs at least one value")
	}
	if len(m) > maxBindings {
		return c, fmt.Errorf("more than %d values", maxBindings)
	}
	var errs []error
	for name, b := range m {
		if !nameRe.MatchString(name) {
			errs = append(errs, fmt.Errorf("value name %q (want %s)", name, nameRe))
			continue
		}
		if len(b.Lookup) > 0 || b.Table != nil || b.Otherwise != "" {
			l, err := b.compileLookup()
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", name, err))
				continue
			}
			c.lookup[name] = l
			continue
		}
		if b.Each == "" {
			e, err := ParseExpr(b.Expr)
			switch {
			case err != nil:
				errs = append(errs, fmt.Errorf("%s: %w", name, err))
			case e.Relative():
				errs = append(errs, fmt.Errorf("%s: @ only means something inside an each", name))
			default:
				c.plain[name] = e
			}
			continue
		}
		list, err := ParseExpr(b.Each)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: each: %w", name, err))
			continue
		}
		if len(b.Fields) == 0 || len(b.Fields) > maxFields {
			errs = append(errs, fmt.Errorf("%s: an each needs 1 to %d fields", name, maxFields))
			continue
		}
		limit := b.Max
		if limit <= 0 || limit > maxEach {
			limit = maxEach
		}
		ce := compiledEach{list: list, fields: map[string]Expr{}, max: limit}
		for f, src := range b.Fields {
			if !nameRe.MatchString(f) {
				errs = append(errs, fmt.Errorf("%s: field name %q (want %s)", name, f, nameRe))
				continue
			}
			e, err := ParseExpr(src)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s.%s: %w", name, f, err))
				continue
			}
			ce.fields[f] = e
		}
		c.each[name] = ce
	}
	return c, errors.Join(errs...)
}

// Names lists the values a mapping produces, sorted.
func (m Mapping) Names() []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// Results lists every value a lookup binding can give (its table's values and Otherwise), sorted
// and each once; false for a binding that is not a lookup. What a lookup gives is the template's own
// words, never the answer's, so a view can hold all of it to a fixed set before anything runs.
func (m Mapping) Results(name string) ([]string, bool) {
	b, ok := m[name]
	if !ok || len(b.Lookup) == 0 {
		return nil, false
	}
	out := []string{b.Otherwise}
	for _, v := range b.Table {
		out = append(out, v)
	}
	slices.Sort(out)
	return slices.Compact(out), true
}

// Fields lists, for an each binding, the field names of its records.
func (m Mapping) Fields(name string) []string {
	b, ok := m[name]
	if !ok || b.Each == "" {
		return nil
	}
	out := make([]string, 0, len(b.Fields))
	for k := range b.Fields {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// ParseAnswer reads a tool's answer: JSON when it is JSON, else the text itself as the root ($). An
// answer above 1 MiB is refused, not read.
func ParseAnswer(text string) (any, error) {
	if len(text) > maxAnswerBytes {
		return nil, fmt.Errorf("the answer is larger than %d bytes", maxAnswerBytes)
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return "", nil
	}
	if c := trimmed[0]; c == '{' || c == '[' || c == '"' {
		var v any
		dec := json.NewDecoder(strings.NewReader(trimmed))
		if err := dec.Decode(&v); err == nil && !dec.More() {
			return v, nil
		}
	}
	return text, nil
}

// apply reads the values out of an answer.
func (c compiled) apply(answer any, loc *time.Location) (Values, error) {
	env := evalEnv{loc: loc}
	out := Values{}
	var errs []error
	for name, e := range c.plain {
		v, err := e.Eval(answer, nil, env)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		out[name] = v
	}
	for name, ce := range c.each {
		v, err := ce.list.Eval(answer, nil, env)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		elems := listOf(v)
		if len(elems) > ce.max {
			elems = elems[:ce.max]
		}
		records := make([]any, 0, len(elems))
		for _, el := range elems {
			rec := map[string]any{}
			for f, fe := range ce.fields {
				fv, err := fe.Eval(answer, el, env)
				if err != nil {
					errs = append(errs, err)
					continue
				}
				rec[f] = fv
			}
			records = append(records, rec)
		}
		out[name] = records
	}
	for name, l := range c.lookup {
		v, err := l.apply(answer, env)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		out[name] = v
	}
	return out, errors.Join(errs...)
}

// Apply compiles the mapping and reads the values out of answer.
func (m Mapping) Apply(answer any, loc *time.Location) (Values, error) {
	c, err := m.Compile()
	if err != nil {
		return nil, err
	}
	return c.apply(answer, loc)
}
