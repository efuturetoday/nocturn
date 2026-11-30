package view_test

import (
	"slices"
	"testing"

	"github.com/efuturetoday/nocturn/internal/agent"
	"github.com/efuturetoday/nocturn/internal/view"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// fakeWorkspace is a workspace as the overview reads it, with every answer set by the test.
type fakeWorkspace struct {
	inv       workspace.Inventory
	agents    []agent.Agent
	memory    string
	budget    int
	files     int
	chunks    int
	indexed   bool
	secrets   []string
	vaultShut bool
}

var _ view.Inspectable = (*fakeWorkspace)(nil)

func (f *fakeWorkspace) Name() string                   { return "main" }
func (f *fakeWorkspace) Inventory() workspace.Inventory { return f.inv }
func (f *fakeWorkspace) Agents() []agent.Agent          { return f.agents }
func (f *fakeWorkspace) AgentAccess(string) (workspace.AgentAccess, error) {
	return workspace.AgentAccess{}, nil
}
func (f *fakeWorkspace) AgentStates() map[string]workspace.AgentState { return nil }
func (f *fakeWorkspace) Memory() string                               { return f.memory }
func (f *fakeWorkspace) MemoryBudget() int                            { return f.budget }
func (f *fakeWorkspace) Documents() (files, chunks int, ok bool) {
	return f.files, f.chunks, f.indexed
}
func (f *fakeWorkspace) DocumentPaths() []string { return nil }
func (f *fakeWorkspace) Secrets() []string       { return f.secrets }
func (f *fakeWorkspace) VaultLocked() bool       { return f.vaultShut }

func server(name string, state workspace.MCPState, tools int) workspace.MCPStatus {
	return workspace.MCPStatus{Name: name, URL: "https://" + name, State: state, Tools: tools, Note: name + " note"}
}

// The verdict is ordered for the reader who opened the view because something is wrong: the locked
// vault first, because it is why nothing can be authorised, then every failure above every errand,
// each kind in the order it was declared.
func TestProblemsPutFailuresFirstInDeclaredOrder(t *testing.T) {
	ov := view.OverviewOf(&fakeWorkspace{
		vaultShut: true,
		inv: workspace.Inventory{MCP: []workspace.MCPStatus{
			server("waiting", workspace.MCPNeedsAuth, 0),
			server("down", workspace.MCPFailed, 0),
			server("up", workspace.MCPConnected, 4),
			server("also-down", workspace.MCPFailed, 0),
		}},
	})

	var names []string
	for _, p := range ov.Problems {
		names = append(names, p.Name)
	}
	if want := []string{"vault", "down", "also-down", "waiting"}; !slices.Equal(names, want) {
		t.Fatalf("problems = %v, want %v", names, want)
	}
	vault, down, waiting := ov.Problems[0], ov.Problems[1], ov.Problems[3]
	if vault.Part != view.PartSecrets || down.Part != view.PartMCP {
		t.Errorf("a problem points at the wrong part: vault → %q, server → %q", vault.Part, down.Part)
	}
	if down.Reason != "down note" || down.Where != "https://down" || down.State != "failed" {
		t.Errorf("a server's problem = %+v, want its note, its URL and its state", down)
	}
	if waiting.Failure {
		t.Error("a server waiting to be authorised is an errand, not a failure")
	}
}

func TestAHealthyWorkspaceHasNoProblems(t *testing.T) {
	ov := view.OverviewOf(&fakeWorkspace{inv: workspace.Inventory{MCP: []workspace.MCPStatus{server("up", workspace.MCPConnected, 2)}}})
	if len(ov.Problems) != 0 {
		t.Errorf("problems = %+v, want none", ov.Problems)
	}
}

// Only a connected server's tools count as contributed: a failed one's count is stale by definition.
func TestServersCountWhatCameUp(t *testing.T) {
	ov := view.OverviewOf(&fakeWorkspace{inv: workspace.Inventory{MCP: []workspace.MCPStatus{
		server("a", workspace.MCPConnected, 3), server("b", workspace.MCPConnected, 2), server("c", workspace.MCPFailed, 9),
	}}})
	if ov.MCP.Up != 2 || ov.MCP.Tools != 5 || len(ov.MCP.Servers) != 3 {
		t.Errorf("mcp = up %d, tools %d, servers %d; want 2, 5, 3", ov.MCP.Up, ov.MCP.Tools, len(ov.MCP.Servers))
	}
}

// Tools are described by shape, not listed: the families answer "can it reach the network" without
// anyone reading forty-seven identifiers.
func TestToolFamiliesAreGroupedBiggestFirst(t *testing.T) {
	ov := view.OverviewOf(&fakeWorkspace{inv: workspace.Inventory{Tools: []string{
		"file_read", "file_write", "file_list", "file_stat",
		"http_read", "http_write",
		"dns_resolve",
		"whoami",
	}}})

	// A name with no underscore is its own family rather than being dropped, and a draw is broken
	// by name, so the order does not change between two looks.
	want := []view.Tally{{Name: "file", Count: 4}, {Name: "http", Count: 2}, {Name: "dns", Count: 1}, {Name: "whoami", Count: 1}}
	if !slices.Equal(ov.Tools.Families, want) {
		t.Errorf("families = %v, want %v", ov.Tools.Families, want)
	}
}

// Only the TOP level. Deeper is the page's business — a breakdown that splits by full directory is
// as long as the corpus.
func TestDocumentsAreCountedByTopLevelDirectory(t *testing.T) {
	got := view.DocumentDirs([]string{"specs/a/b/c.md", "specs/x.md", "rfcs/0001.md", "README.md"})
	want := []view.Tally{{Name: "specs/", Count: 2}, {Name: "(root)/", Count: 1}, {Name: "rfcs/", Count: 1}}
	if !slices.Equal(got, want) {
		t.Errorf("dirs = %v, want %v", got, want)
	}
}

// The catalog's ceiling is enforced, so being at it is a fact the overview states rather than one a
// surface has to work out.
func TestMemoryAtItsBudgetIsFull(t *testing.T) {
	for _, tc := range []struct {
		name   string
		memory string
		full   bool
		notes  int
	}{
		{"empty", "", false, 0},
		{"under", "- a\n- b", false, 2},
		{"at", "- 0123456789abcdefgh", true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := view.OverviewOf(&fakeWorkspace{memory: tc.memory, budget: 20}).Memory
			if m.Full != tc.full || len(m.Notes) != tc.notes {
				t.Errorf("memory = %+v, want full %v with %d notes", m, tc.full, tc.notes)
			}
		})
	}
}

// A locked vault knows no names, and says so rather than showing an empty list.
func TestALockedVaultIsSaidToBe(t *testing.T) {
	s := view.OverviewOf(&fakeWorkspace{vaultShut: true}).Secrets
	if !s.Locked || len(s.Names) != 0 {
		t.Errorf("secrets = %+v, want locked and no names", s)
	}
}
