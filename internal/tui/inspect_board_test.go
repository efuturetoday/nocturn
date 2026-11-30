package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/internal/agent"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/view"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// fakeInspectable is a workspace as the view sees it, with every answer set by the test.
type fakeInspectable struct {
	name      string
	inv       workspace.Inventory
	agents    []agent.Agent
	access    map[string]workspace.AgentAccess
	memory    string
	budget    int
	files     int
	chunks    int
	indexed   bool // false: no embedder, search is off
	paths     []string
	secrets   []string
	vaultShut bool
}

var _ view.Inspectable = (*fakeInspectable)(nil)

func (f *fakeInspectable) Name() string                   { return f.name }
func (f *fakeInspectable) Inventory() workspace.Inventory { return f.inv }
func (f *fakeInspectable) Agents() []agent.Agent          { return f.agents }
func (f *fakeInspectable) AgentAccess(name string) (workspace.AgentAccess, error) {
	return f.access[name], nil
}
func (f *fakeInspectable) AgentStates() map[string]workspace.AgentState { return nil }
func (f *fakeInspectable) Memory() string                               { return f.memory }
func (f *fakeInspectable) MemoryBudget() int                            { return f.budget }
func (f *fakeInspectable) Documents() (files, chunks int, ok bool) {
	return f.files, f.chunks, f.indexed
}
func (f *fakeInspectable) DocumentPaths() []string { return f.paths }
func (f *fakeInspectable) Secrets() []string       { return f.secrets }
func (f *fakeInspectable) VaultLocked() bool       { return f.vaultShut }

// inspect is an inspector over ws at a width wide enough that nothing here wraps.
func inspect(ws *fakeInspectable) inspector { return inspectorOf(ws, 200) }

func server(name string, state workspace.MCPState, tools int) workspace.MCPStatus {
	return workspace.MCPStatus{Name: name, URL: "https://" + name, State: state, Tools: tools}
}

// The verdict is ordered for the reader who opened the view because something is wrong: the locked
// vault first, because it is why nothing can be authorised, then every failure above every errand,
// each kind in the order it was declared.
func TestProblemsPutFailuresFirstInDeclaredOrder(t *testing.T) {
	ws := &fakeInspectable{
		vaultShut: true,
		inv: workspace.Inventory{MCP: []workspace.MCPStatus{
			server("waiting", workspace.MCPNeedsAuth, 0),
			server("down", workspace.MCPFailed, 0),
			server("up", workspace.MCPConnected, 4),
			server("also-down", workspace.MCPFailed, 0),
		}},
	}

	got := inspect(ws).problems()

	var names []string
	for _, p := range got {
		names = append(names, p.Name)
	}
	want := []string{"vault", "down", "also-down", "waiting"}
	if !slices.Equal(names, want) {
		t.Fatalf("problems = %v, want %v", names, want)
	}
	if got[0].Goto != sectionSecrets || got[1].Goto != sectionMCP {
		t.Errorf("a problem points at the wrong page: vault → %d, server → %d", got[0].Goto, got[1].Goto)
	}
	if got[3].Bad {
		t.Error("a server waiting to be authorised is an errand, not a failure")
	}
}

func TestAHealthyWorkspaceHasNoProblems(t *testing.T) {
	ws := &fakeInspectable{inv: workspace.Inventory{MCP: []workspace.MCPStatus{server("up", workspace.MCPConnected, 2)}}}

	if got := inspect(ws).problems(); len(got) != 0 {
		t.Errorf("problems = %+v, want none", got)
	}
}

// Fixed slots are the point of the board, so every section is there, in boardOrder, even for a
// workspace that has nothing in it.
func TestTheBoardHoldsEverySectionInItsSlot(t *testing.T) {
	got := inspect(&fakeInspectable{}).board()

	if len(got) != len(boardOrder) {
		t.Fatalf("board has %d sections, want %d", len(got), len(boardOrder))
	}
	for i, s := range got {
		if s.ID != boardOrder[i] {
			t.Errorf("slot %d holds %s, want %s", i, s.ID.Title(), boardOrder[i].Title())
		}
		if s.Count == "" {
			t.Errorf("%s has no metric on an empty workspace; an empty section still says so", s.ID.Title())
		}
	}
}

// The metric in each header is the one fact a section is scanned for.
func TestEachSectionCountsWhatItHolds(t *testing.T) {
	tests := []struct {
		name string
		ws   fakeInspectable
		id   sectionID
		want string
	}{
		{"no agents", fakeInspectable{}, sectionAgents, "0"},
		{"agents", fakeInspectable{agents: []agent.Agent{{Name: "a"}, {Name: "b"}}}, sectionAgents, "2"},
		{"no servers", fakeInspectable{}, sectionMCP, "none"},
		{"servers", fakeInspectable{inv: workspace.Inventory{MCP: []workspace.MCPStatus{
			server("up", workspace.MCPConnected, 1), server("down", workspace.MCPFailed, 0),
		}}}, sectionMCP, "1 of 2 up"},
		{"no extensions", fakeInspectable{}, sectionExtensions, "none"},
		// Counted apart: a plugin brings tools, a skill brings instructions.
		{"extensions", fakeInspectable{inv: workspace.Inventory{
			Plugins: []string{"p"}, Skills: []string{"s1", "s2"},
		}}, sectionExtensions, "1 plugins · 2 skills"},
		{"tools", fakeInspectable{inv: workspace.Inventory{Tools: []string{"a", "b", "c"}}}, sectionTools, "3"},
		{"search off", fakeInspectable{}, sectionKnowledge, "off"},
		{"nothing indexed", fakeInspectable{indexed: true}, sectionKnowledge, "empty"},
		{"indexed", fakeInspectable{indexed: true, files: 3, chunks: 9}, sectionKnowledge, "3 files"},
		{"no notes", fakeInspectable{memory: "  \n"}, sectionMemory, "empty"},
		{"notes", fakeInspectable{memory: "- a\n- b\n", budget: 2048}, sectionMemory, "2 notes"},
		{"vault locked", fakeInspectable{vaultShut: true}, sectionSecrets, "locked"},
		{"vault open", fakeInspectable{secrets: []string{"x"}}, sectionSecrets, "1 · unlocked"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := inspect(&tt.ws).section(tt.id)
			if s.ID != tt.id {
				t.Errorf("section(%s) came back as %s", tt.id.Title(), s.ID.Title())
			}
			if s.Count != tt.want {
				t.Errorf("%s count = %q, want %q", tt.id.Title(), s.Count, tt.want)
			}
		})
	}
}

// A capped body ends by saying how much it left out, so a cut list never reads as a complete one,
// and the board's height stays the same at four entries and at forty.
func TestCappedSectionsSayWhatTheyLeftOut(t *testing.T) {
	names := func(prefix string, n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = prefix + string(rune('a'+i))
		}
		return out
	}
	var agents []agent.Agent
	for _, n := range names("agent-", 6) {
		agents = append(agents, agent.Agent{Name: n})
	}
	tests := []struct {
		name string
		ws   fakeInspectable
		id   sectionID
		last string
	}{
		{"agents", fakeInspectable{agents: agents}, sectionAgents, "+2 more agents"},
		{"extensions", fakeInspectable{inv: workspace.Inventory{
			Plugins: names("p-", 3), Skills: names("s-", 3),
		}}, sectionExtensions, "+2 more extensions"},
		{"secrets", fakeInspectable{secrets: names("key-", 6)}, sectionSecrets, "+2 more secrets"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := inspect(&tt.ws).section(tt.id).Body
			if len(body) > boardBodyCap+1 {
				t.Errorf("%d body lines, want at most %d and a line saying what is left", len(body), boardBodyCap)
			}
			if got := body[len(body)-1].Note; got != tt.last {
				t.Errorf("last line = %q, want %q", got, tt.last)
			}
		})
	}
}

// Whether it asks is the one security fact on the board: an agent that may ask a human is the one
// drawn as a warning.
func TestAnAgentThatAsksStandsOut(t *testing.T) {
	ws := &fakeInspectable{
		agents: []agent.Agent{{Name: "watch", When: "@hourly"}, {Name: "tidy"}},
		access: map[string]workspace.AgentAccess{
			"watch": {Accepted: map[string]permtree.Cell{"http_read": permtree.Ask}},
			"tidy":  {Pending: []string{"file_write"}},
		},
	}

	body := inspect(ws).sectionAgents().Body

	if body[0].Tone != toneWarn || body[1].Tone != toneDim {
		t.Errorf("tones = %d, %d; want the asking agent warned and the other dim", body[0].Tone, body[1].Tone)
	}
	if body[1].Note != "never asks · request pending · manual" {
		t.Errorf("an agent with no schedule and a pending request reads %q", body[1].Note)
	}
}

// The gauge turns to a warning at nine tenths of the budget: past the ceiling notes are dropped from
// every prompt, and the board is the only place that says so before it happens.
func TestTheMemoryGaugeWarnsNearTheCeiling(t *testing.T) {
	tests := []struct {
		used int
		want tone
	}{
		{50, toneDim},
		{89, toneDim},
		{90, toneWarn},
		{120, toneWarn},
	}
	for _, tt := range tests {
		ws := &fakeInspectable{memory: strings.Repeat("x", tt.used), budget: 100}
		gauge := inspect(ws).sectionMemory().Body[0]
		if gauge.Tone != tt.want {
			t.Errorf("%d of 100 bytes: tone %d, want %d", tt.used, gauge.Tone, tt.want)
		}
		if gauge.Bar == "" {
			t.Errorf("%d of 100 bytes: the first line has no gauge", tt.used)
		}
	}
}

// The toolset is described by where it comes from: only CONNECTED servers count as contributing.
func TestToolsAreSplitByWhereTheyComeFrom(t *testing.T) {
	ws := &fakeInspectable{inv: workspace.Inventory{
		Tools: []string{"file_read", "file_write", "gh_issue", "gh_pr", "notify"},
		MCP:   []workspace.MCPStatus{server("gh", workspace.MCPConnected, 2), server("x", workspace.MCPFailed, 7)},
	}}

	first := inspect(ws).sectionTools().Body[0]

	if first.Name != "2 from mcp" || first.Note != "3 built-in, plugins and skills" {
		t.Errorf("origin line = %q / %q", first.Name, first.Note)
	}
}

// The knowledge section shows the breakdown the app cached, never more than its cap.
func TestKnowledgeShowsTheCachedBreakdown(t *testing.T) {
	ws := &fakeInspectable{indexed: true, files: 10, chunks: 40}
	in := inspect(ws)
	in.docDirs = []boardLine{{Note: "specs/ 7"}, {Note: "notes/ 3"}, {Note: "a"}, {Note: "b"}}

	body := in.sectionKnowledge().Body

	if len(body) != boardBodyCap {
		t.Fatalf("%d lines, want the cap of %d", len(body), boardBodyCap)
	}
	if body[0].Name != "40 chunks" || body[1].Note != "specs/ 7" {
		t.Errorf("body = %+v", body)
	}
}
