package agentkit

import (
	"fmt"
	"maps"
	"strings"
)

// turnView is what ONE turn was handed: the tools the model may call, the skills it may load, and
// the system prompt naming them. All three are resolved together, once, at the top of a turn.
//
// Together is the point. The skill catalog goes into the system prompt and skill_load goes into the
// toolset; resolving them at two moments would let a turn advertise a skill its load tool no longer
// knows, or the reverse. One resolution per turn makes that unrepresentable.
type turnView struct {
	tools  ToolSet
	skills SkillSet
	system string
}

// view asks the configured functions for this turn's inputs. Callers take it once and pass it down.
// A function left unset stands for nothing of that kind.
func (c *config) view() turnView {
	v := turnView{}
	if c.toolsFn != nil {
		v.tools = c.toolsFn()
	}
	if c.skillsFn != nil {
		v.skills = c.skillsFn()
	}
	if c.systemFn != nil {
		v.system = c.systemFn()
	}
	if len(v.skills) > 0 {
		// The tools the model sees are the session's plus skill_load, which pulls a skill body into
		// context on demand. Merged into a copy: v.tools came from the consumer and stays untouched.
		merged := make(ToolSet, len(v.tools)+1)
		maps.Copy(merged, v.tools)
		lt := v.skills.LoadTool()
		merged[lt.Spec().Name] = lt
		v.tools = merged
	}
	return v
}

// conversation is what the model is sent this turn: the system prompt with the skills catalog, which
// is ephemeral and never stored, followed by the durable history. history must be the caller's own
// copy, since the loop appends to what this returns.
func (v turnView) conversation(history []Message) []Message {
	sys := v.systemPrompt()
	if sys == "" {
		return history
	}
	return append([]Message{{Role: RoleSystem, Content: sys}}, history...)
}

// systemPrompt is the consumer's system prompt with the skills catalog after it, or "" when there is
// neither.
func (v turnView) systemPrompt() string {
	sys := v.system
	if len(v.skills) > 0 {
		sys += "\n\n" + skillsCatalog(v.skills)
	}
	return strings.TrimSpace(sys)
}

// skillsCatalog lists the skills by name and description, the part of a skill the model sees until it
// loads one.
func skillsCatalog(skills SkillSet) string {
	var b strings.Builder
	b.WriteString("Available skills — call ")
	b.WriteString(loadSkillToolName)
	b.WriteString(" with a name to load one's full instructions:\n")
	for _, k := range skills.Specs() {
		fmt.Fprintf(&b, "- %s: %s\n", k.Name, k.Description)
	}
	return b.String()
}
