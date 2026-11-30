package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

var _ permissionViewer = (*workspace.Workspace)(nil)

// permsInspectable is a workspace that can render its tree.
type permsInspectable struct {
	fakeInspectable
	v   permtree.View
	err error
}

func (f *permsInspectable) PermissionView(time.Time) (permtree.View, error) { return f.v, f.err }

func permsFake(t *testing.T) *permsInspectable {
	t.Helper()
	tree, err := permtree.New(
		[]permtree.Node{{ID: "builtin/file_read"}, {ID: "builtin/file_write", Target: permtree.Path}, {ID: "mcp/s/deploy"}},
		[]permtree.Rule{
			{Node: "builtin/file_write", Target: "notes/*", Holder: permtree.Agent("scribe"), Cell: permtree.Allow, Source: permtree.SourceOwner},
			{Node: "builtin/file_read", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.SourceOwner},
		}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return &permsInspectable{v: tree.View([]permtree.Holder{permtree.Chat, permtree.Agent("scribe")}, time.Now())}
}

func TestInspect_PermissionsBoardAndPage(t *testing.T) {
	in := inspect(&permsFake(t).fakeInspectable)
	if sec := in.sectionPermissions(); sec.Count != "none" {
		t.Errorf("a workspace that cannot render its tree = %q, want none", sec.Count)
	}

	f := permsFake(t)
	in = inspectorOf(f, 200)
	sec := in.sectionPermissions()
	if sec.Count != "2 holders" || len(sec.Body) != 2 || sec.Body[1].Name != "agent:scribe" || !strings.Contains(sec.Body[1].Note, "1 allow") {
		t.Errorf("board = %+v", sec)
	}
	page := in.pagePermissions()
	if len(page.Blocks) != 2 {
		t.Fatalf("blocks = %+v", page.Blocks)
	}
	scribe := strings.Join(page.Blocks[1].Body, "\n")
	for _, want := range []string{"builtin/file_write [notes/*]", "allow", "set by owner"} {
		if !strings.Contains(scribe, want) {
			t.Errorf("agent page lacks %q:\n%s", want, scribe)
		}
	}

	in.filter = "notes"
	if page = in.pagePermissions(); len(page.Blocks) != 1 || page.Blocks[0].Name != "agent:scribe" {
		t.Errorf("filtered blocks = %+v", page.Blocks)
	}
	if !sectionPermissions.Filterable() {
		t.Error("the permissions page offers no filter")
	}
}

func TestInspect_PermissionsUnreadable(t *testing.T) {
	f := permsFake(t)
	f.err = errors.New("permissions.json cannot be used: bad version")
	in := inspectorOf(f, 200)
	if sec := in.sectionPermissions(); sec.Count != "unreadable" || sec.Body[0].Tone != toneBad {
		t.Errorf("board = %+v", sec)
	}
	if p := in.pagePermissions(); !strings.Contains(p.Summary, "nothing is allowed") {
		t.Errorf("page = %+v", p)
	}
}

func TestInspect_PermissionsHasItsSlotAndDigit(t *testing.T) {
	if len(inspect(&fakeInspectable{}).board()) != len(boardOrder) || boardOrder[len(boardOrder)-1] != sectionPermissions {
		t.Error("the permissions section is not the last slot of the board")
	}
	if int(sectionPermissions) != 8 {
		t.Errorf("digit %d opens it, want 8", sectionPermissions)
	}
}
