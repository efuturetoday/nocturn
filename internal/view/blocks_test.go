package view_test

import (
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/view"
)

func TestBlocks_NilWhenNoneShown(t *testing.T) {
	if got := view.Blocks(nil); got != nil {
		t.Fatalf("Blocks(nil) = %+v, want nil so the wire omits it", got)
	}
	got := view.Blocks([]agentkit.Block{{Kind: "table", Title: "T", Body: "{}"}})
	if len(got) != 1 || got[0] != (view.Block{Kind: "table", Title: "T", Body: "{}"}) {
		t.Fatalf("Blocks = %+v", got)
	}
}
