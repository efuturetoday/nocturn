package agentkit

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// ToolSet is the tools available to a session, keyed by name — a plain named map, so index, range,
// len and delete all work; the domain methods just sit on top. Immutability and agent attenuation
// are by convention: Select returns a COPY, so an agent's subset simply lacks the tools it may not
// use (a missing key is unreachable) and cannot widen the parent.
type ToolSet map[string]Tool

// NewToolSet builds a ToolSet keyed by each tool's Spec().Name, validating every spec. It returns an
// error if any tool's spec is invalid or two tools share a name — so a ToolSet never holds an
// invalid or colliding tool. (Building the map literal directly bypasses this guarantee.)
func NewToolSet(tools ...Tool) (ToolSet, error) {
	set := make(ToolSet, len(tools))
	for _, t := range tools {
		if t == nil {
			return nil, errors.New("agentkit: nil tool")
		}
		spec := t.Spec()
		if err := spec.Validate(); err != nil {
			return nil, err
		}
		if _, dup := set[spec.Name]; dup {
			return nil, fmt.Errorf("agentkit: duplicate tool name %q", spec.Name)
		}
		set[spec.Name] = t
	}
	return set, nil
}

// Select returns a NEW ToolSet holding only tools whose name satisfies keep. A tool outside the
// subset is UNREACHABLE (Call reports "unknown"), a hard bound — not merely hidden from the model.
func (t ToolSet) Select(keep func(name string) bool) ToolSet {
	out := make(ToolSet)
	for name, tool := range t {
		if keep(name) {
			out[name] = tool
		}
	}
	return out
}

// PromptNoter is a Tool that brings a note for the system prompt: what a model offered the tool must
// know beyond the tool's own description, such as how its output fits the answer. The tools of one
// family return one note. agentkit puts the notes nowhere itself; whoever writes the system prompt
// collects them with PromptNotes, so a family that is not offered says nothing.
type PromptNoter interface {
	Tool
	PromptNote() string
}

// PromptNotes is the notes the tools in t bring, each once, in the order of the tools' names: what a
// system prompt adds for exactly the tools offered.
func (t ToolSet) PromptNotes() []string {
	names := make([]string, 0, len(t))
	for name := range t {
		names = append(names, name)
	}
	sort.Strings(names)
	var notes []string
	seen := make(map[string]bool)
	for _, name := range names {
		n, ok := t[name].(PromptNoter)
		if !ok {
			continue
		}
		if note := strings.TrimSpace(n.PromptNote()); note != "" && !seen[note] {
			seen[note] = true
			notes = append(notes, note)
		}
	}
	return notes
}

// Specs returns the tool declarations for the model, sorted by name.
func (t ToolSet) Specs() []ToolSpec {
	specs := make([]ToolSpec, 0, len(t))
	for _, tool := range t {
		specs = append(specs, tool.Spec())
	}
	sort.Slice(specs, func(i, j int) bool { return specs[i].Name < specs[j].Name })
	return specs
}

// Call looks up name and runs its Tool.Call. It assigns a fresh call-instance id (from a counter
// carried in ctx, so nested calls form a parent/child forest — the name is tool identity, the id is
// call identity for the same tool called several times or nested) and emits ToolStart/ToolEnd around
// the run. The name and the arguments ride the call's ctx (CallingTool, CallArgs), and so does where
// the call's blocks go (Show): onto its ToolEnd. A CallGuard on ctx is asked first; its refusal is the call's error. A ResultFilter on ctx
// rewrites what the tool produced, before the caller and the ToolEnd event see it. The images the
// tool attached (AttachImages) ride on its ToolEnd and go on to the call around it. An unknown tool is
// a non-fatal error surfaced to the model.
func (t ToolSet) Call(ctx context.Context, name, args string) (string, error) {
	tool, ok := t[name]
	if !ok {
		return "", t.unknown(name)
	}
	parent := frameFrom(ctx)
	id := nextCallID(ctx)
	Emit(ctx, ToolStart{Frame: parent, ID: id, Tool: name, Args: args})
	start := time.Now()
	pausedStart := pausedNanos(ctx)
	callCtx, made := withMade(withArgs(withTool(withFrame(ctx, id), name), args), false)
	callCtx, shown := withShown(callCtx)
	out, err := guardedCall(callCtx, tool, name, args)
	images := made.take()
	if len(images) > 0 && made.parent != nil {
		made.parent.add(images...)
	}
	var blocks []Block
	if err == nil {
		blocks = shown.take()
	}
	// Duration is ACTIVE execution time — any out-of-band approval wait that parked this call (or a
	// nested one) is subtracted, so the live stream matches the persisted duration and the frozen UI.
	Emit(ctx, ToolEnd{Frame: parent, ID: id, Tool: name, Args: args, Result: out, Images: images, Err: err, Duration: activeSince(ctx, start, pausedStart), Blocks: blocks})
	return out, err
}

// maxListedTools bounds how many names an unknown-tool error lists, so a large set does not flood the
// conversation with a wall of names.
const maxListedTools = 40

// unknown is the error for a call to a tool the set does not hold. It names the tools that ARE there,
// sorted, so a model that misremembered or invented a name can correct itself on the next step
// instead of guessing again.
func (t ToolSet) unknown(name string) error {
	names := make([]string, 0, len(t))
	for n := range t {
		names = append(names, n)
	}
	sort.Strings(names)
	if len(names) == 0 {
		return fmt.Errorf("agentkit: unknown tool %q; no tools are available", name)
	}
	more := ""
	if len(names) > maxListedTools {
		more = fmt.Sprintf(" and %d more", len(names)-maxListedTools)
		names = names[:maxListedTools]
	}
	return fmt.Errorf("agentkit: unknown tool %q; available: %s%s", name, strings.Join(names, ", "), more)
}
