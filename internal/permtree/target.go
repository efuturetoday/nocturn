package permtree

import (
	"github.com/efuturetoday/nocturn/internal/mail"
	"github.com/efuturetoday/nocturn/internal/netgate"
	"github.com/efuturetoday/nocturn/internal/pathgate"
	"github.com/efuturetoday/nocturn/internal/sshgate"
)

// TargetType is what a tool's target argument is. Each type owns its one matcher and the widenings it
// offers an answer; no call site passes either. The zero value is a tool with no target mapping.
type TargetType string

const (
	// Host is a network host, matched by netgate ("*.example.com" covers the domain and below).
	Host TargetType = "host"
	// Path is a path, matched by pathgate ("notes/*" covers one level, "*" not crossing "/").
	Path TargetType = "path"
	// Address is a mail address, matched by mail.AddressMatch (case folded, "*@domain").
	Address TargetType = "address"
	// Glob is any other string: "*" any run of characters, "?" one, everything else literal.
	Glob TargetType = "glob"
	// SSH is a command on a host, "<user>@<host> <command>", matched by sshgate: a pattern names the
	// host as Host does (a login before it optional) and the command word by word
	// ("*.example.com docker ps *").
	SSH TargetType = "ssh"
)

// matcher is what a target type is: how a pattern covers a target, the wider patterns an answer may
// choose, and, for a type with a grammar of its own, which patterns it refuses. Each type delegates
// to the leaf package that owns its meaning; a new type is one row of targetTypes.
type matcher struct {
	match    func(pattern, target string) bool
	widen    func(target string) []string
	validate func(pattern string) error // nil: any pattern
}

// targetTypes is the register of target types, one row each.
var targetTypes = map[TargetType]matcher{
	Host:    {match: netgate.Match, widen: netgate.Suggest},
	Path:    {match: pathgate.Match, widen: pathgate.Suggest},
	Address: {match: mail.AddressMatch, widen: mail.SendSuggestions},
	Glob:    {match: globMatch},
	SSH:     {match: sshgate.Match, widen: sshgate.Suggest, validate: sshgate.ValidatePattern},
}

// Validate refuses a type that is not registered. The zero value (no mapping) is valid.
func (t TargetType) Validate() error {
	if _, ok := targetTypes[t]; ok || t == "" {
		return nil
	}
	return errorf("unknown target type %q", t)
}

// Match reports whether a pattern covers a target. An empty pattern or target covers nothing, and so
// does any pattern of an unknown type.
func (t TargetType) Match(pattern, target string) bool {
	m, ok := targetTypes[t]
	return ok && pattern != "" && target != "" && m.match(pattern, target)
}

// ValidatePattern refuses a pattern the type's matcher would never let cover a target, so the owner
// learns it when setting the rule rather than by a rule that silently decides nothing. Only a type
// with a grammar of its own (ssh) refuses any.
func (t TargetType) ValidatePattern(pattern string) error {
	if m, ok := targetTypes[t]; ok && m.validate != nil {
		if err := m.validate(pattern); err != nil {
			return errorf("%v", err)
		}
	}
	return nil
}

// Widen lists the wider patterns an answer may choose instead of the exact target: the parent domain
// of a host, the containing folder of a path, everyone at an address's domain, a command's first words
// with any arguments or the same command on the parent domain's hosts. A glob offers none, and
// no type ever offers "*": allowing everything is something the owner writes out.
func (t TargetType) Widen(target string) []string {
	if m, ok := targetTypes[t]; ok && m.widen != nil {
		return m.widen(target)
	}
	return nil
}

// globMatch matches "*" (any run, "/" included) and "?" (one character); everything else is literal.
// It backtracks only to the last star, so it is linear in practice and never recursive.
func globMatch(pattern, s string) bool {
	p, n := []rune(pattern), []rune(s)
	pi, ni := 0, 0
	star, mark := -1, 0
	for ni < len(n) {
		switch {
		case pi < len(p) && (p[pi] == '?' || p[pi] == n[ni]):
			pi++
			ni++
		case pi < len(p) && p[pi] == '*':
			star, mark = pi, ni
			pi++
		case star >= 0:
			pi = star + 1
			mark++
			ni = mark
		default:
			return false
		}
	}
	for pi < len(p) && p[pi] == '*' {
		pi++
	}
	return pi == len(p)
}
