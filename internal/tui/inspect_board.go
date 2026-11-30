package tui

import (
	"fmt"
	"strings"

	"github.com/efuturetoday/nocturn/internal/view"
)

// problemsCap is how many wrapped lines a reason gets on the board. Three is about 330 characters,
// which covers every real transport error; what does not fit says where the rest is. The page has
// no cap at all.
const problemsCap = 3

// capReason bounds a reason on the BOARD and says where the rest of it is. The board has six other
// sections to show; a stack trace would take all of it. Nothing is lost — the section's own page
// wraps the same text with no cap at all, and the pointer names the digit that opens it.
func capReason(lines []string, at sectionID) []string {
	if len(lines) <= problemsCap {
		return lines
	}
	lines = lines[:problemsCap]
	lines[problemsCap-1] = fmt.Sprintf("%s… [%d] for the rest", lines[problemsCap-1], at)
	return lines
}

// boardBodyCap bounds every section's body, so the board's height does not depend on the data. This
// is what makes "the verdict is on the first screen" true at three files and at three thousand.
const boardBodyCap = 4

// problems is the verdict as the board draws it: the overview's problems, worst first as it orders
// them, each reason wrapped and capped and pointing at the page that has the rest.
func (in inspector) problems() []problem {
	out := make([]problem, 0, len(in.ov.Problems))
	for _, p := range in.ov.Problems {
		at := sectionOf(p.Part)
		out = append(out, problem{
			Bad: p.Failure, Name: p.Name, State: p.State, Where: p.Where, Goto: at,
			Reason: capReason(wrap(p.Reason, in.width), at),
		})
	}
	return out
}

// sectionOf is the section that shows a part of the overview.
func sectionOf(p view.Part) sectionID {
	switch p {
	case view.PartAgents:
		return sectionAgents
	case view.PartMCP:
		return sectionMCP
	case view.PartExtensions:
		return sectionExtensions
	case view.PartTools:
		return sectionTools
	case view.PartKnowledge:
		return sectionKnowledge
	case view.PartMemory:
		return sectionMemory
	case view.PartSecrets:
		return sectionSecrets
	}
	return sectionBoard
}

// board is the eight sections, always all eight and always in boardOrder.
func (in inspector) board() []boardSection {
	out := make([]boardSection, 0, len(boardOrder))
	for _, id := range boardOrder {
		out = append(out, in.section(id))
	}
	return out
}

// section is one box of the board, by its id.
func (in inspector) section(id sectionID) boardSection {
	switch id {
	case sectionAgents:
		return in.sectionAgents()
	case sectionMCP:
		return in.sectionMCP()
	case sectionExtensions:
		return in.sectionExtensions()
	case sectionTools:
		return in.sectionTools()
	case sectionKnowledge:
		return in.sectionKnowledge()
	case sectionMemory:
		return in.sectionMemory()
	case sectionSecrets:
		return in.sectionSecrets()
	case sectionPermissions:
		return in.sectionPermissions()
	}
	return boardSection{ID: id}
}

func (in inspector) sectionAgents() boardSection {
	s := boardSection{ID: sectionAgents}
	agents := in.ov.Agents
	s.Count = fmt.Sprint(len(agents))
	for _, ag := range agents {
		if len(s.Body) == boardBodyCap {
			s.Body = append(s.Body, more(len(agents)-boardBodyCap, "agents"))
			break
		}
		when := ag.When
		if when == "" {
			when = "manual"
		}
		// Whether it asks is the one field on this board that is a SECURITY fact: it decides whether an
		// unattended run may ask a human for permission or must refuse on its own. So it is coloured,
		// and the schedule beside it is not.
		t := toneDim
		if ag.Asks {
			t = toneWarn
		}
		s.Body = append(s.Body, boardLine{Name: ag.Name, Note: agentState(ag) + " · " + when, Tone: t})
	}
	return s
}

func (in inspector) sectionMCP() boardSection {
	s := boardSection{ID: sectionMCP}
	mcp := in.ov.MCP.Servers
	if len(mcp) == 0 {
		s.Count = "none"
		s.Body = append(s.Body, boardLine{Name: "none declared", Note: "add an mcp/*.json", Tone: toneDim})
		return s
	}
	s.Count = fmt.Sprintf("%d of %d up", in.ov.MCP.Up, len(mcp))
	for _, m := range mcp {
		if len(s.Body) == boardBodyCap {
			s.Body = append(s.Body, more(len(mcp)-boardBodyCap, "servers"))
			break
		}
		line := boardLine{Name: m.Name, Note: string(m.State), Tone: toneDim}
		switch m.State {
		case view.MCPStateConnected:
			line.Note = fmt.Sprintf("connected · %d tools", m.Tools)
			line.Tone = toneGood
		case view.MCPStateFailed:
			line.Tone = toneBad
		default:
			line.Tone = toneWarn
		}
		s.Body = append(s.Body, line)
	}
	return s
}

func (in inspector) sectionExtensions() boardSection {
	s := boardSection{ID: sectionExtensions}
	inv := in.ov
	if len(inv.Plugins)+len(inv.Skills) == 0 {
		s.Count = "none"
		s.Body = append(s.Body, boardLine{Name: "none installed", Note: "see sdk/_template", Tone: toneDim})
		return s
	}
	// Counted apart, not summed. A plugin contributes TOOLS and a skill contributes INSTRUCTIONS —
	// different authority, different consequence, so "7 extensions" would be a number about nothing.
	s.Count = fmt.Sprintf("%d plugins · %d skills", len(inv.Plugins), len(inv.Skills))
	for _, p := range inv.Plugins {
		if len(s.Body) == boardBodyCap {
			break
		}
		s.Body = append(s.Body, boardLine{Name: p, Note: "plugin", Tone: toneDim})
	}
	for _, k := range inv.Skills {
		if len(s.Body) == boardBodyCap {
			break
		}
		s.Body = append(s.Body, boardLine{Name: k, Note: "skill", Tone: toneDim})
	}
	if rest := len(inv.Plugins) + len(inv.Skills) - len(s.Body); rest > 0 {
		s.Body = append(s.Body, more(rest, "extensions"))
	}
	return s
}

// sectionTools describes the toolset by SHAPE rather than by listing it. Forty-seven identifiers do
// not answer "can it write a file"; `file 7` does, in one line that stays true at any size.
func (in inspector) sectionTools() boardSection {
	s := boardSection{ID: sectionTools}
	tools := in.ov.Tools
	s.Count = fmt.Sprint(len(tools.Names))

	fromMCP := in.ov.MCP.Tools
	rest := max(len(tools.Names)-fromMCP, 0)
	s.Body = append(s.Body, boardLine{
		Name: fmt.Sprintf("%d from mcp", fromMCP),
		Note: fmt.Sprintf("%d built-in, plugins and skills", rest),
		Tone: toneDim,
	})
	for _, line := range tallyLines(tools.Families, familiesPerLine, boardBodyCap-1) {
		s.Body = append(s.Body, boardLine{Name: "", Note: line, Tone: toneDim})
	}
	return s
}

func (in inspector) sectionKnowledge() boardSection {
	s := boardSection{ID: sectionKnowledge}
	k := in.ov.Knowledge
	files, chunks := k.Files, k.Chunks
	switch {
	case !k.On:
		s.Count = "off"
		s.Body = append(s.Body, boardLine{Name: "search is off", Note: "no embedding endpoint", Tone: toneDim})
		return s
	case files == 0:
		s.Count = "empty"
		s.Body = append(s.Body, boardLine{Name: "nothing indexed", Note: "put files in mnt/knowledge", Tone: toneDim})
		return s
	}
	s.Count = fmt.Sprintf("%d files", files)
	s.Body = append(s.Body, boardLine{Name: fmt.Sprintf("%d chunks", chunks), Note: "mnt/knowledge", Tone: toneDim})
	// The breakdown by top-level directory, not the first few paths. "specs/ 142" stays informative
	// at three files and at three thousand; a prefix of a list stops being informative at about ten.
	for _, line := range in.docDirs {
		if len(s.Body) == boardBodyCap {
			break
		}
		s.Body = append(s.Body, line)
	}
	return s
}

func (in inspector) sectionMemory() boardSection {
	s := boardSection{ID: sectionMemory}
	mem := in.ov.Memory
	notes := mem.Notes
	if len(notes) == 0 {
		s.Count = "empty"
		s.Body = append(s.Body, boardLine{Name: "no notes yet", Note: "the assistant writes these itself", Tone: toneDim})
		return s
	}
	s.Count = fmt.Sprintf("%d notes", len(notes))

	// The gauge comes before the notes, because the ceiling is the more urgent fact. It is ENFORCED:
	// entries past it are dropped from every prompt, silently, and until now nothing on screen said
	// so. A catalog at 1.9K of 2K matters more than any two note titles.
	used, budget := mem.Used, mem.Budget
	t := toneDim
	if used*100/max(budget, 1) >= 90 {
		t = toneWarn
	}
	s.Body = append(s.Body, boardLine{
		Bar:  gauge(used, budget, 14),
		Note: fmt.Sprintf("%s of %s in every prompt", bytesShort(used), bytesShort(budget)),
		Tone: t,
	})
	for _, n := range notes {
		if len(s.Body) == boardBodyCap {
			s.Body = append(s.Body, more(len(notes)-(boardBodyCap-1), "notes"))
			break
		}
		s.Body = append(s.Body, boardLine{Name: "", Note: n, Tone: toneDim})
	}
	return s
}

func (in inspector) sectionSecrets() boardSection {
	s := boardSection{ID: sectionSecrets}
	names := in.ov.Secrets.Names
	if in.ov.Secrets.Locked {
		s.Count = "locked"
		s.Body = append(s.Body, boardLine{Name: "vault locked", Note: "no master key", Tone: toneBad})
		return s
	}
	s.Count = fmt.Sprintf("%d · unlocked", len(names))
	if len(names) == 0 {
		s.Body = append(s.Body, boardLine{Name: "none stored", Note: "nocturn secret set <name>", Tone: toneDim})
		return s
	}
	// Names only, never values. The rule the sandbox runs on, applied to the screen: that a
	// credential exists is something a person needs to know; what it says is not.
	shown := min(len(names), boardBodyCap)
	s.Body = append(s.Body, boardLine{Note: strings.Join(names[:shown], " · "), Tone: toneDim})
	if rest := len(names) - shown; rest > 0 {
		s.Body = append(s.Body, more(rest, "secrets"))
	}
	return s
}

// more is the line that says what was left out. Every capped list ends in one, so a cap is never
// silent — a list that stops without saying so reads as a list that is complete.
func more(n int, noun string) boardLine {
	return boardLine{Note: fmt.Sprintf("+%d more %s", n, noun), Tone: toneDim}
}

// agentState says in a word what an agent's column lets an unattended run do when it needs a human:
// ask one out of band, or refuse on its own; and that it asks for more than it was given.
func agentState(ag view.Agent) string {
	state := "never asks"
	if ag.Asks {
		state = "asks"
	}
	if len(ag.Pending) > 0 {
		state += " · request pending"
	}
	return state
}
