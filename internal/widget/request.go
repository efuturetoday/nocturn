package widget

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/efuturetoday/nocturn/internal/permtree"
)

// A widget's and a watch's column of the permission tree starts with nothing. What they ask for is
// a request, as an agent's tools: is: every call they can make, which the owner accepts (the
// workspace writes the rules) or does not. The request is enumerated, never guessed: the source with
// every value each control may set, and each action key's call with the same.

// Call is one call a widget or a watch can make.
type Call struct {
	Tool string `json:"tool"`
	Args string `json:"args"`
	// Attended is a call a person sets off (an action key): it may ask them. A refresh is never
	// attended, and an Ask there is a refusal.
	Attended bool `json:"attended,omitempty"`
}

// Request is everything one widget or watch can call, and its hash: what accepting it stored. The
// hash also covers what the owner accepts beyond the calls (a watch's condition, the actions it then
// takes on its own and the values they read) and what the calls reach beyond themselves (Config.Reach),
// so a description, or a reach, that changes any of them is a request the owner has not seen.
type Request struct {
	Holder permtree.Holder `json:"holder"`
	Calls  []Call          `json:"calls"`
	Hash   string          `json:"hash"`
}

// maxCombos bounds the parameter combinations a request enumerates.
const maxCombos = 64

// combos is every assignment of the choices over the fixed params.
func combos(fixed map[string]string, choices map[string][]string) ([]map[string]string, error) {
	out := []map[string]string{maps.Clone(fixed)}
	if out[0] == nil {
		out[0] = map[string]string{}
	}
	for _, name := range slices.Sorted(maps.Keys(choices)) {
		values := choices[name]
		if len(values) == 0 {
			continue
		}
		var next []map[string]string
		for _, base := range out {
			for _, v := range values {
				m := maps.Clone(base)
				m[name] = v
				next = append(next, m)
			}
		}
		if len(next) > maxCombos {
			return nil, fmt.Errorf("the controls make more than %d combinations of parameters", maxCombos)
		}
		out = next
	}
	return out, nil
}

// choicesOf is every value the controls offer for each parameter they set.
func choicesOf(controls []Control, env Env) map[string][]string {
	choices := map[string][]string{}
	for _, c := range controls {
		for name, vs := range c.Choices(env) {
			choices[name] = append(choices[name], vs...)
		}
	}
	return choices
}

// offered refuses a parameter a control sets whose value no control offers. The request enumerates
// such a parameter by the controls' values alone, so a value outside them would be a call the owner
// never saw: a parameter is either fixed or one of the values its controls offer, never both.
func offered(params map[string]string, controls []Control, env Env) error {
	choices := choicesOf(controls, env)
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(params)) {
		if vs := choices[name]; len(vs) > 0 && !slices.Contains(vs, params[name]) {
			errs = append(errs, fmt.Errorf("param %q is %q, which its controls do not offer (they offer %s)",
				name, params[name], strings.Join(vs, ", ")))
		}
	}
	return errors.Join(errs...)
}

// request enumerates the calls of a source and the controls' calls over every combination; effects
// is what the owner accepts beyond them and reach what the calls reach beyond themselves (nil:
// nothing), both hashed with them.
func request(h permtree.Holder, src Source, params map[string]string, controls []Control, effects []byte,
	reach func([]Call) []byte, env Env) (Request, error) {
	choices := choicesOf(controls, env)
	var actions []Source
	for _, c := range controls {
		actions = append(actions, c.Calls()...)
	}
	all, err := combos(params, choices)
	if err != nil {
		return Request{}, err
	}
	seen := map[Call]bool{}
	r := Request{Holder: h}
	add := func(s Source, p map[string]string, attended bool) error {
		args, err := s.With(p)
		if err != nil {
			return err
		}
		c := Call{Tool: s.Tool, Args: args, Attended: attended}
		if !seen[c] {
			seen[c] = true
			r.Calls = append(r.Calls, c)
		}
		return nil
	}
	for _, p := range all {
		if err := add(src, p, false); err != nil {
			return Request{}, err
		}
		for _, a := range actions {
			if err := add(a, p, true); err != nil {
				return Request{}, err
			}
		}
	}
	slices.SortFunc(r.Calls, func(a, b Call) int {
		return strings.Compare(a.Tool+"\x00"+a.Args+fmt.Sprint(a.Attended), b.Tool+"\x00"+b.Args+fmt.Sprint(b.Attended))
	})
	sum := sha256.New()
	fmt.Fprintf(sum, "%s\n", h)
	for _, c := range r.Calls {
		fmt.Fprintf(sum, "%s\x00%s\x00%v\n", c.Tool, c.Args, c.Attended)
	}
	fmt.Fprintf(sum, "effects\x00%s\n", effects)
	if reach != nil {
		fmt.Fprintf(sum, "reach\x00%s\n", reach(r.Calls))
	}
	r.Hash = hex.EncodeToString(sum.Sum(nil))[:16]
	return r, nil
}

// Tools lists the tools a request calls, sorted.
func (r Request) Tools() []string {
	var out []string
	for _, c := range r.Calls {
		if !slices.Contains(out, c.Tool) {
			out = append(out, c.Tool)
		}
	}
	slices.Sort(out)
	return out
}

// canonical is v as JSON with every object's keys sorted, so a hash of it does not move when a
// store rewrites the same description.
func canonical(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return nil, err
	}
	return json.Marshal(doc)
}
