package workspace

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/memory"
	"github.com/efuturetoday/nocturn/internal/profile"
)

// This file builds what the model is told about itself: the workspace persona (or an agent's
// instructions) plus the live memory index, folded together per turn.

// defaultPersona is the built-in system prompt used when a workspace has no PERSONA.md.
const defaultPersona = "You are nocturn, a concise, helpful assistant. Reach for a tool when it answers " +
	"the question better than you can, and say what you did in one line rather than narrating a plan first."

// composePrompt builds a session's system prompt: the base identity (the workspace persona, or an
// agent's instructions), the notes the offered tools bring (agentkit.PromptNoter: how visual output is
// shown, for one) and the live memory index. offered is the runner's cage, so the memory block is
// omitted for a runner that cannot touch memory at all — showing an agent facts it has no tool to
// maintain would burn tokens and leak the user's notes into a cage that was deliberately narrowed —
// and a family of tools that is not offered says nothing.
//
// An empty memory and tools without notes yield the base prompt unchanged: a fresh workspace pays
// nothing, and the model still learns the capability exists from memory_write's description.
func composePrompt(base string, mem *memory.Store, offered agentkit.ToolSet) string {
	return base + toolNotes(offered) + memoryBlock(mem, hasTool(offered))
}

// maxToolNotes is the most bytes the tools' notes add to a prompt, all families together. Like the
// memory index they are paid for in every turn, so a note past it is left out (in the order of the
// tools' names): the tool still describes itself.
const maxToolNotes = 2 << 10

// toolNotes is the offered tools' notes, each once, within maxToolNotes.
func toolNotes(offered agentkit.ToolSet) string {
	var b strings.Builder
	for _, note := range offered.PromptNotes() {
		if b.Len()+len(note)+2 > maxToolNotes {
			continue
		}
		b.WriteString("\n\n")
		b.WriteString(note)
	}
	return b.String()
}

// memoryBlock is the memory index as the prompt holds it, empty when has offers no memory tool.
func memoryBlock(mem *memory.Store, has func(name string) bool) string {
	canUseMemory := has("memory_read") || has("memory_write")
	if mem == nil || !canUseMemory {
		return ""
	}
	index := mem.Index()
	if index == "" {
		return ""
	}
	const openTag = "\n\n<memory note=\"what you have chosen to remember about this user; " +
		"the links are files you can memory_read\">\n"
	return openTag + index + "\n</memory>"
}

// withProfile adds what the system prompt says about the household profile, for a runner whose cage
// holds its tools: what is missing, and that values are proposed and written only with profile_set.
func withProfile(prompt string, household *profile.Store, has func(name string) bool) string {
	if household == nil || !(has(profile.GetTool) || has(profile.SetTool)) {
		return prompt
	}
	return prompt + "\n\n" + profile.PromptLine(household.Get())
}

// hasTool adapts a ToolSet to a membership test.
func hasTool(ts agentkit.ToolSet) func(string) bool {
	return func(name string) bool {
		_, ok := ts[name]
		return ok
	}
}

// resolvePersona returns the workspace system prompt: the PERSONA.md override in the workspace root
// if present and non-empty, else defaultPersona. PERSONA.md lives in the ROOT — control-plane, never
// a tool-reachable path — so the model can neither read nor rewrite its own identity; a self-writable
// persona would be a prompt-injection vector onto the assistant itself.
func resolvePersona(dir string, log *slog.Logger) string {
	data, err := os.ReadFile(filepath.Join(dir, "PERSONA.md"))
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			// A real read error (permissions, I/O) on an existing PERSONA.md must not
			// silently swap in the wrong identity — surface it rather than mask it.
			log.Warn("workspace: reading PERSONA.md, using default", "dir", dir, "err", err)
		}
		return defaultPersona
	}
	if body := strings.TrimSpace(string(data)); body != "" {
		return body
	}
	return defaultPersona
}
