// Package kinds is the register of gate Kinds: what each Kind of action is allowed to do, stated once,
// beside the Kind, as a Spec. The permission tree's defaults are read from the register (a chat's
// cell from the attended rule, an accepted agent request from the unattended one, the target type of
// the tools that check it from Target), so a new Kind is a Spec and one line where the register is
// built, never an edit to the tree.
//
// A Kind is checked by the tool itself with a Target (net, file, mail.send …), or names the default
// of a tool whose call carries no target the caller chooses (notify, remind). Anything else a tool
// is decided by its name.
package kinds

import (
	"errors"
	"fmt"
	"sort"
)

// Rule is what a policy does with an action of a Kind. The zero value is invalid on purpose: a Spec
// that forgets a Rule fails when the register is built instead of meaning "allow".
type Rule int

const (
	// Allow runs the action without asking.
	Allow Rule = iota + 1
	// Ask asks a human; the answer may be remembered up to "always" (the human chooses).
	Ask
)

func (r Rule) String() string {
	switch r {
	case Allow:
		return "allow"
	case Ask:
		return "ask"
	default:
		return fmt.Sprintf("Rule(%d)", int(r))
	}
}

// Spec is what a Kind may do. The Kind string is also the key clients translate into words: no label
// lives here, so nothing a person reads in an approval comes from the daemon's prose.
type Spec struct {
	Kind string
	// Attended rules a chat a human is watching: the call shows in the transcript as it happens.
	Attended Rule
	// Unattended rules a run nobody watches (a fired agent): an Ask goes out of band, and with no
	// approver wired it is denied.
	Unattended Rule
	// Voice reports whether a spoken session may use the Kind at all. A voice session that may not is
	// denied, not asked: there is nothing to look at while it speaks.
	Voice bool
	// Target names what the Kind's Target is, as a permission tree's target type: "host", "path",
	// "address", "glob" or "ssh". It is the target type of every tool that checks the Kind. "" is a
	// Kind whose check carries no target the caller chooses.
	Target string
	// Confirms names the Kinds a tool governed by this one also checks as a confirmation: asked of
	// whoever has the tool, every time, and remembered nowhere in the tree (what an answer allows is
	// kept by the tool, as a trusted host key is). Such a Kind is registered with a Spec of its own.
	Confirms []string
}

// Registry is the set of registered Kinds.
type Registry struct {
	specs map[string]Spec
}

// New builds a register from specs. It refuses an empty Kind, a Kind given twice and a Spec with a
// missing Rule.
func New(specs ...Spec) (*Registry, error) {
	r := &Registry{specs: make(map[string]Spec, len(specs))}
	for _, s := range specs {
		switch {
		case s.Kind == "":
			return nil, errors.New("kinds: a spec without a Kind")
		case !valid(s.Attended) || !valid(s.Unattended):
			return nil, fmt.Errorf("kinds: %q needs both an attended and an unattended rule", s.Kind)
		}
		if _, dup := r.specs[s.Kind]; dup {
			return nil, fmt.Errorf("kinds: %q registered twice", s.Kind)
		}
		r.specs[s.Kind] = s
	}
	return r, nil
}

func valid(r Rule) bool { return r == Allow || r == Ask }

// Kinds lists the registered Kinds, sorted.
func (r *Registry) Kinds() []string {
	out := make([]string, 0, len(r.specs))
	for k := range r.specs {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Spec returns the Spec of kind and whether it is registered.
func (r *Registry) Spec(kind string) (Spec, bool) {
	s, ok := r.specs[kind]
	return s, ok
}
