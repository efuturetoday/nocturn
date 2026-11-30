package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/internal/workspace"
)

// The filter is a case-insensitive substring and nothing cleverer: the lists are alphabetical, and a
// ranking would only make them unpredictable.
func TestFilteredIsACaseInsensitiveSubstring(t *testing.T) {
	all := []string{"file_read", "File_Write", "http_get", "profile"}
	tests := []struct {
		filter string
		want   []string
	}{
		{"", all},
		{"   ", all},
		{"file", []string{"file_read", "File_Write", "profile"}},
		{"FILE_", []string{"file_read", "File_Write"}},
		{" http ", []string{"http_get"}},
		{"nothing", []string{}},
	}
	for _, tt := range tests {
		in := inspector{filter: tt.filter}
		if got := in.filtered(all); !slices.Equal(got, tt.want) {
			t.Errorf("filtered(%q) = %v, want %v", tt.filter, got, tt.want)
		}
	}
}

func TestCountSummaryMentionsTheFilterOnlyWhenOn(t *testing.T) {
	tests := []struct {
		shown, total int
		want         string
	}{
		{12, 12, "12 tools"},
		{0, 0, "0 tools"},
		{3, 12, "3 of 12 tools"},
	}
	for _, tt := range tests {
		if got := countSummary(tt.shown, tt.total, "tools"); got != tt.want {
			t.Errorf("countSummary(%d, %d) = %q, want %q", tt.shown, tt.total, got, tt.want)
		}
	}
}

// A grid page narrowed by the filter shows only the matches and says how many of how many.
func TestAFilteredPageSaysHowMuchItShows(t *testing.T) {
	ws := &fakeInspectable{inv: workspace.Inventory{Tools: []string{"file_read", "file_write", "notify"}}}
	in := inspect(ws)
	in.filter = "file"

	p := in.page(sectionTools)

	if p.Summary != "2 of 3 tools" {
		t.Errorf("summary = %q", p.Summary)
	}
	if len(p.Grid) != 2 || p.Columns != 3 {
		t.Errorf("grid = %d cells in %d columns, want 2 in 3", len(p.Grid), p.Columns)
	}
}

// Past the ceiling the catalog is cut at build time, and the page says so first rather than leaving
// the reader to infer it.
func TestTheMemoryPageStatesTheDrop(t *testing.T) {
	tests := []struct {
		name    string
		memory  string
		atLimit bool
	}{
		{"under the budget", "- one\n- two", false},
		{"at the budget", strings.Repeat("x", 20), true},
		{"over it", strings.Repeat("x", 30), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := inspect(&fakeInspectable{memory: tt.memory, budget: 20}).page(sectionMemory)
			dropped := len(p.Blocks) > 0 && p.Blocks[0].Name == "at the ceiling"
			if dropped != tt.atLimit {
				t.Errorf("the page says notes are dropped: %v, want %v", dropped, tt.atLimit)
			}
		})
	}
}

// A locked vault knows no names, and the page must not show an empty list as if it were the answer.
func TestTheSecretsPageOfALockedVaultListsNothing(t *testing.T) {
	p := inspect(&fakeInspectable{vaultShut: true, secrets: []string{"leak"}}).page(sectionSecrets)

	if len(p.Grid) != 0 || !strings.Contains(p.Summary, "locked") {
		t.Errorf("page = %+v, want no names and the reason", p)
	}
}

// An MCP server's page block carries its whole note, and the block's look follows its state.
func TestServerPagesShowTheirState(t *testing.T) {
	ws := &fakeInspectable{inv: workspace.Inventory{MCP: []workspace.MCPStatus{
		server("up", workspace.MCPConnected, 3),
		server("down", workspace.MCPFailed, 0),
		server("waiting", workspace.MCPNeedsAuth, 0),
	}}}

	p := inspect(ws).page(sectionMCP)

	if p.Summary != "3 declared · 1 connected · 3 tools contributed" {
		t.Errorf("summary = %q", p.Summary)
	}
	want := []tone{toneGood, toneBad, toneWarn}
	for i, b := range p.Blocks {
		if b.Tone != want[i] {
			t.Errorf("%s: tone %d, want %d", b.Name, b.Tone, want[i])
		}
	}
}

func TestTheBoardHasNoPage(t *testing.T) {
	p := inspect(&fakeInspectable{}).page(sectionBoard)

	if p.Summary != "" || len(p.Blocks)+len(p.Grid) != 0 {
		t.Errorf("page(board) = %+v, want nothing", p)
	}
}

// Before the workspace is open the view is drawn honestly: the board holds its empty slots, a page
// says it is opening, and there is no verdict to give. While the view is shut nothing is built.
func TestTheViewBeforeTheWorkspaceOpens(t *testing.T) {
	a := newTestApp(t)

	if got := a.page(sectionTools); got.Summary != "" {
		t.Errorf("page while shut = %+v, want nothing built", got)
	}

	a.inspectOpen.Set(true)

	if got := a.problems(); got != nil {
		t.Errorf("problems = %+v, want none before the workspace exists", got)
	}
	if got := a.page(sectionTools); got.Summary != "opening…" {
		t.Errorf("page summary = %q, want it to say it is opening", got.Summary)
	}
	board := a.board()
	if len(board) != len(boardOrder) {
		t.Fatalf("board has %d slots, want %d", len(board), len(boardOrder))
	}
	for i, s := range board {
		if s.ID != boardOrder[i] || s.Count != "" || len(s.Body) != 0 {
			t.Errorf("slot %d = %+v, want an empty %s", i, s, boardOrder[i].Title())
		}
	}
}

// The knowledge page states the index's totals, then narrows the paths and counts the matches
// against every path, not against what the board summarised.
func TestTheKnowledgePageFiltersThePaths(t *testing.T) {
	ws := &fakeInspectable{indexed: true, files: 10, chunks: 40, paths: []string{"specs/a.md", "notes/b.md"}}
	in := inspect(ws)
	in.filter = "spec"

	p := in.page(sectionKnowledge)

	if p.Summary != "10 files · 40 chunks · mnt/knowledge — 1 of 2 match" {
		t.Errorf("summary = %q", p.Summary)
	}
	if len(p.Grid) != 1 || p.Grid[0].Left != "specs/a.md" {
		t.Errorf("grid = %+v, want the one match", p.Grid)
	}
}
