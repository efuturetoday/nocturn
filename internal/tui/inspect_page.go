package tui

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	"github.com/efuturetoday/nocturn/internal/view"
)

// page is a section shown whole: nothing capped, nothing truncated. The board has no page of its
// own, so it is empty.
func (in inspector) page(id sectionID) subPage {
	switch id {
	case sectionAgents:
		return in.pageAgents()
	case sectionMCP:
		return in.pageMCP()
	case sectionExtensions:
		return in.pageExtensions()
	case sectionTools:
		return in.pageTools()
	case sectionKnowledge:
		return in.pageKnowledge()
	case sectionMemory:
		return in.pageMemory()
	case sectionSecrets:
		return in.pageSecrets()
	case sectionPermissions:
		return in.pagePermissions()
	}
	return subPage{}
}

func (in inspector) pageAgents() subPage {
	agents := in.ov.Agents
	p := subPage{Summary: fmt.Sprintf("%d declared", len(agents))}
	for _, ag := range agents {
		when := ag.When
		if when == "" {
			when = "no schedule · fired by hand"
		}
		b := pageBlock{
			Icon: "⏺", Tone: toneGood, Name: ag.Name, State: agentState(ag),
			Meta: when + " · model " + cmp.Or(ag.Model, "default") + " · effort " + string(ag.Effort) + " · budget " + budget(ag.BudgetMs).String(),
			Body: wrap(ag.Description, in.width),
		}
		if !ag.Asks {
			b.Tone = toneDim
		}
		switch {
		case len(ag.Pending) > 0:
			b.Extra = "asks for, not given: " + strings.Join(ag.Pending, " · ") + " — nocturn agent accept " + ag.Name
		case len(ag.Tools) > 0:
			b.Extra = strings.Join(ag.Tools, " · ")
		default:
			b.Extra = "no tools: a pure reasoner"
		}
		p.Blocks = append(p.Blocks, b)
	}
	return p
}

func (in inspector) pageMCP() subPage {
	mcp := in.ov.MCP
	p := subPage{Summary: fmt.Sprintf("%d declared · %d connected · %d tools contributed",
		len(mcp.Servers), mcp.Up, mcp.Tools)}
	for _, m := range mcp.Servers {
		b := pageBlock{
			Name: m.Name, State: string(m.State),
			Meta: fmt.Sprintf("%s · %d tools", m.URL, m.Tools),
			// Whole. This is the string the view exists to deliver, and the page is the one place
			// with no cap on it at all: a long transport error becomes lines to scroll rather than
			// eighteen runes to guess at.
			Body: wrap(m.Note, in.width),
		}
		switch m.State {
		case view.MCPStateConnected:
			b.Icon, b.Tone = "⏺", toneGood
		case view.MCPStateFailed:
			b.Icon, b.Tone = "✗", toneBad
		default:
			b.Icon, b.Tone = "!", toneWarn
		}
		p.Blocks = append(p.Blocks, b)
	}
	return p
}

func (in inspector) pageExtensions() subPage {
	inv := in.ov
	p := subPage{Summary: fmt.Sprintf("%d plugins · %d skills", len(inv.Plugins), len(inv.Skills))}
	for _, name := range inv.Plugins {
		p.Blocks = append(p.Blocks, pageBlock{
			Icon: "⏺", Tone: toneGood, Name: name, State: "plugin",
			Meta: "sandboxed · contributes tools",
		})
	}
	for _, name := range inv.Skills {
		p.Blocks = append(p.Blocks, pageBlock{
			Icon: "⏺", Tone: toneDim, Name: name, State: "skill",
			Meta: "instructions the model can load",
		})
	}
	return p
}

func (in inspector) pageTools() subPage {
	all := in.ov.Tools.Names
	tools := in.filtered(all)
	p := subPage{Columns: 3, Summary: countSummary(len(tools), len(all), "tools")}
	for _, t := range tools {
		p.Grid = append(p.Grid, gridCell{Left: t})
	}
	return p
}

func (in inspector) pageKnowledge() subPage {
	all := in.ws.DocumentPaths()
	paths := in.filtered(all)
	files, chunks := in.ov.Knowledge.Files, in.ov.Knowledge.Chunks
	p := subPage{
		Columns: 2,
		Summary: fmt.Sprintf("%d files · %d chunks · mnt/knowledge — %s",
			files, chunks, countSummary(len(paths), len(all), "match")),
	}
	for _, path := range paths {
		p.Grid = append(p.Grid, gridCell{Left: path})
	}
	return p
}

func (in inspector) pageMemory() subPage {
	mem := in.ov.Memory
	notes := mem.Notes
	shown := in.filtered(notes)
	used, budget := mem.Used, mem.Budget

	p := subPage{Summary: fmt.Sprintf("%s of %s in every prompt · %s",
		bytesShort(used), bytesShort(budget), countSummary(len(shown), len(notes), "notes"))}
	// The drop is stated rather than left to be inferred. Past the ceiling the catalog is silently
	// truncated at build time, and a reader who cannot see that is reading a list that lies.
	if mem.Full {
		p.Blocks = append(p.Blocks, pageBlock{
			Icon: "✗", Tone: toneBad, Name: "at the ceiling", State: "notes are being dropped",
			Body: wrap("the catalog is built until the budget runs out and then stops — notes past it "+
				"never reach the model. Shorten some descriptions, or remove notes that have stopped "+
				"being true.", in.width),
		})
	}
	for _, n := range shown {
		p.Blocks = append(p.Blocks, pageBlock{Tone: toneDim, Body: wrap(n, in.width)})
	}
	return p
}

func (in inspector) pageSecrets() subPage {
	if in.ov.Secrets.Locked {
		return subPage{Summary: "the vault is locked — no master key, so not even the names are known"}
	}
	names := in.ov.Secrets.Names
	p := subPage{Columns: 3, Summary: fmt.Sprintf("%d stored · names only, never values", len(names))}
	for _, n := range names {
		p.Grid = append(p.Grid, gridCell{Left: n})
	}
	return p
}

// budget is an agent's per-run wall-clock as the view carries it, in milliseconds.
func budget(ms int64) time.Duration { return time.Duration(ms) * time.Millisecond }

// filtered narrows a list by the page's filter: case-insensitive substring, no ranking. The lists it
// serves are alphabetical, and a clever order would only make them unpredictable.
func (in inspector) filtered(all []string) []string {
	q := strings.ToLower(strings.TrimSpace(in.filter))
	if q == "" {
		return all
	}
	out := make([]string, 0, len(all))
	for _, s := range all {
		if strings.Contains(strings.ToLower(s), q) {
			out = append(out, s)
		}
	}
	return out
}

// countSummary says how much of a list is on screen, and only mentions the filter when one is on.
func countSummary(shown, total int, noun string) string {
	if shown == total {
		return fmt.Sprintf("%d %s", total, noun)
	}
	return fmt.Sprintf("%d of %d %s", shown, total, noun)
}
