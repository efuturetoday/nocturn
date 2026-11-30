package view

import (
	"cmp"
	"path"
	"slices"
	"strings"
	"time"
)

// Overview answers the question a person opens a workspace's page for: what can this assistant do
// right now, and is any of it broken. The verdict comes first (Problems), then each part of the
// workspace with the facts a summary of it is built from.
//
// It states facts and leaves their presentation to the surface: a reason is one string, not lines
// wrapped to a width, and a list is whole, not capped to a board's four lines. What is computed here
// is what two surfaces would otherwise each compute, and could disagree on — which servers count as
// problems and in which order, how many tools came from servers, what the knowledge base holds.
type Overview struct {
	Name      string    `json:"name"`
	Problems  []Problem `json:"problems"`
	Agents    []Agent   `json:"agents"`
	MCP       Servers   `json:"mcp"`
	Plugins   []string  `json:"plugins"`
	Skills    []string  `json:"skills"`
	Tools     Tools     `json:"tools"`
	Knowledge Knowledge `json:"knowledge"`
	Memory    Memory    `json:"memory"`
	Secrets   Secrets   `json:"secrets"`
}

// Part names one part of the overview, so a problem can say where it is explained in full.
type Part string

const (
	PartAgents     Part = "agents"
	PartMCP        Part = "mcp"
	PartExtensions Part = "extensions"
	PartTools      Part = "tools"
	PartKnowledge  Part = "knowledge"
	PartMemory     Part = "memory"
	PartSecrets    Part = "secrets"
)

// Problem is something that was configured and is not working.
type Problem struct {
	// Failure is something broken, as against an errand a person can go and run (a server waiting
	// for somebody to sign in).
	Failure bool   `json:"failure"`
	Name    string `json:"name"`
	State   string `json:"state"`
	Where   string `json:"where,omitempty"`
	Reason  string `json:"reason"`
	Part    Part   `json:"part"` // the part that explains it in full
}

// Servers is the declared MCP servers, with how many came up and what they contributed.
type Servers struct {
	Servers []MCPServer `json:"servers"`
	Up      int         `json:"up"`    // connected
	Tools   int         `json:"tools"` // tools the connected ones contributed
}

// Tools is every tool the model can reach, and their shape.
type Tools struct {
	Names []string `json:"names"`
	// Families groups the names by the part before their first underscore, biggest first. The prefix
	// convention is real in this codebase — file_, http_, remind_, memory_ — and grouping by it is
	// how "can it reach the network" is answered without reading every name.
	Families []Tally `json:"families"`
}

// Tally is a name and how many of something it stands for.
type Tally struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// Knowledge is the indexed corpus under mnt/knowledge.
type Knowledge struct {
	// On is false when no embedding endpoint is configured, which is a different thing from an
	// empty corpus.
	On     bool `json:"on"`
	Files  int  `json:"files"`
	Chunks int  `json:"chunks"`
}

// Memory is the catalog of the assistant's notes, folded into every prompt up to a budget.
type Memory struct {
	Notes  []string `json:"notes"`
	Used   int      `json:"used"`   // bytes of the catalog
	Budget int      `json:"budget"` // bytes of it that reach a prompt
	// Full says notes are being dropped. The budget is enforced: the catalog is built until it runs
	// out and then stops, silently, so a reader who cannot see this is reading a list that lies.
	Full bool `json:"full"`
}

// Secrets is the names of the credentials a workspace holds. Never the values — the rule the sandbox
// runs on, applied to a screen: that a credential exists is something a person needs to know; what
// it says is not.
type Secrets struct {
	// Locked is a vault without its master key: nothing is known, not even the names, and no MCP
	// server can be authorised.
	Locked bool     `json:"locked"`
	Names  []string `json:"names"`
}

// OverviewOf reads the workspace once into its overview.
func OverviewOf(w Inspectable) Overview {
	inv := w.Inventory()
	ov := Overview{
		Name:    w.Name(),
		Agents:  Agents(w, time.Now()),
		Plugins: inv.Plugins,
		Skills:  inv.Skills,
		Tools:   Tools{Names: inv.Tools, Families: tally(inv.Tools, family)},
		Secrets: Secrets{Locked: w.VaultLocked(), Names: w.Secrets()},
	}
	ov.MCP.Servers = mcpServersOf(inv.MCP, inv.Proposals)
	for _, s := range ov.MCP.Servers {
		if s.State == MCPStateConnected {
			ov.MCP.Up++
			ov.MCP.Tools += s.Tools
		}
	}
	files, chunks, on := w.Documents()
	ov.Knowledge = Knowledge{On: on, Files: files, Chunks: chunks}

	index := strings.TrimSpace(w.Memory())
	ov.Memory = Memory{Used: len(index), Budget: w.MemoryBudget()}
	ov.Memory.Full = ov.Memory.Used >= ov.Memory.Budget
	if index != "" {
		for n := range strings.SplitSeq(index, "\n") {
			ov.Memory.Notes = append(ov.Memory.Notes, strings.TrimSpace(n))
		}
	}

	ov.Problems = problems(ov)
	return ov
}

// problems is the verdict: everything configured that is not working, worst first. A locked vault
// comes before a server that is merely waiting to be authorised, because it is the reason the
// authorising cannot happen.
func problems(ov Overview) []Problem {
	var out []Problem
	if ov.Secrets.Locked {
		out = append(out, Problem{
			Failure: true, Name: "vault", State: "locked", Part: PartSecrets,
			Reason: "no master key, so no credential can be read and no MCP server can be authorised",
		})
	}
	for _, s := range ov.MCP.Servers {
		if s.State == MCPStateConnected {
			continue
		}
		out = append(out, Problem{
			Failure: s.State == MCPStateFailed, Name: s.Name, State: string(s.State),
			Where: s.URL, Reason: s.Note, Part: PartMCP,
		})
	}
	// A failure sorts above an errand, and within each the order is the order they were declared —
	// stable, so the list does not reshuffle under the reader between two looks.
	slices.SortStableFunc(out, func(a, b Problem) int {
		switch {
		case a.Failure == b.Failure:
			return 0
		case a.Failure:
			return -1
		default:
			return 1
		}
	})
	return out
}

// DocumentDirs is the knowledge base by top-level directory, biggest first. "specs/ 142" stays
// informative at three files and at three thousand; a prefix of a list of paths stops being
// informative at about ten. Apart from the overview because the paths are a walk of the index, which
// a surface does only when the file count has changed.
func DocumentDirs(paths []string) []Tally { return tally(paths, topDir) }

// family is a tool's family: the part of its name before the first underscore.
func family(tool string) string {
	name, _, _ := strings.Cut(tool, "_")
	return name
}

// topDir is the top-level directory a path lies in, (root)/ for one at the top.
func topDir(p string) string {
	dir := path.Dir(p)
	if dir == "." || dir == "/" {
		return "(root)/"
	}
	if i := strings.IndexByte(dir, '/'); i > 0 {
		dir = dir[:i] // the TOP level only; deeper is the page's business
	}
	return dir + "/"
}

// tally counts names by a key, biggest first, then by name: a stable order, so a summary does not
// reshuffle when two draw.
func tally(names []string, key func(string) string) []Tally {
	if len(names) == 0 {
		return nil
	}
	counts := map[string]int{}
	for _, n := range names {
		counts[key(n)]++
	}
	out := make([]Tally, 0, len(counts))
	for name, n := range counts {
		out = append(out, Tally{Name: name, Count: n})
	}
	slices.SortFunc(out, func(a, b Tally) int {
		if c := cmp.Compare(b.Count, a.Count); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return out
}
