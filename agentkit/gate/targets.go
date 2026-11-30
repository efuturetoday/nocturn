package gate

import (
	"slices"

	"github.com/efuturetoday/nocturn/agentkit"
)

// A tool may declare, beside its spec, what a policy needs to decide a call before it is made: where
// its call carries the Target it checks (WithTargets), and that it only reads (WithReadOnly). Each
// tool's own file says so where the tool is made; there is no table of tools beside them. The two
// compose in either order: a tool wrapped with both answers both.

// Targeted is a tool that says where its call carries the Target it checks: JSON pointers into its
// arguments ("/url", "/to"), each naming a string or an array of strings. A policy that decides a
// call before it is made (a standing call whose request is reviewed ahead) reads the targets from
// there, the way the tool itself reads them, without running it.
type Targeted interface {
	agentkit.Tool
	TargetArgs() []string
}

// ReadOnly is a tool that declares it only reads: a call changes nothing anywhere (no write, no
// message sent, no state kept), so repeating it with nobody watching (a refresh) has no effect but
// its answer. The declaration is the tool author's; a policy may require it, never infer it.
type ReadOnly interface {
	agentkit.Tool
	ReadOnly() bool
}

// IsReadOnly reports whether t declares that it only reads.
func IsReadOnly(t agentkit.Tool) bool {
	r, ok := t.(ReadOnly)
	return ok && r.ReadOnly()
}

// WithTargets is t declaring that the Target it checks is at args in its arguments.
func WithTargets(t agentkit.Tool, args ...string) agentkit.Tool {
	tg := targeted{Tool: t, args: slices.Clone(args)}
	if IsReadOnly(t) {
		return readOnlyTargeted{tg}
	}
	return tg
}

// WithReadOnly is t declaring that it only reads (ReadOnly).
func WithReadOnly(t agentkit.Tool) agentkit.Tool {
	if tg, ok := t.(targeted); ok {
		return readOnlyTargeted{tg}
	}
	return readOnly{Tool: t}
}

// targeted is a tool with its target arguments declared.
type targeted struct {
	agentkit.Tool
	args []string
}

var _ Targeted = targeted{}

// TargetArgs are the JSON pointers the tool's Target is read from.
func (t targeted) TargetArgs() []string { return slices.Clone(t.args) }

// readOnly is a tool declared to only read.
type readOnly struct{ agentkit.Tool }

var _ ReadOnly = readOnly{}

// ReadOnly says the tool only reads.
func (readOnly) ReadOnly() bool { return true }

// readOnlyTargeted is a tool with its target arguments declared that only reads.
type readOnlyTargeted struct{ targeted }

var (
	_ Targeted = readOnlyTargeted{}
	_ ReadOnly = readOnlyTargeted{}
)

// ReadOnly says the tool only reads.
func (readOnlyTargeted) ReadOnly() bool { return true }
