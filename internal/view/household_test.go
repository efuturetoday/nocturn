package view_test

import (
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/internal/view"
)

// named is a workspace as the view reads it: a name, a title, and optionally its "for a while".
type named struct{ name string }

func (n named) Name() string  { return n.name }
func (n named) Title() string { return n.name }

type whiled struct {
	named
	d time.Duration
}

func (w whiled) ForAWhile() time.Duration { return w.d }

// The workspace list carries how long "for a while" lasts in each workspace, so Settings shows what an
// answer will really keep; a workspace that does not say leaves it out.
func TestWorkspaces_CarryTheirForAWhile(t *testing.T) {
	got := view.Workspaces([]view.Named{named{"b"}, whiled{named{"a"}, 30 * time.Minute}})
	if len(got) != 2 || got[0].Name != "a" || got[1].Name != "b" {
		t.Fatalf("Workspaces = %+v, want a then b", got)
	}
	if got[0].ForAWhileMs != (30 * time.Minute).Milliseconds() {
		t.Errorf("a's ForAWhileMs = %d, want 30 minutes", got[0].ForAWhileMs)
	}
	if got[1].ForAWhileMs != 0 {
		t.Errorf("b's ForAWhileMs = %d, want none", got[1].ForAWhileMs)
	}
}
