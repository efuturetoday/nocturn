package work_test

import (
	"testing"

	"github.com/efuturetoday/nocturn/internal/work"
)

func TestBlockPlace(t *testing.T) {
	checkEntries(t, nil, false, []blockCase{
		{work.Block{Block: work.BlockPlace}, ""},
		{work.Block{Block: work.BlockPlace, Path: "/where"}, "takes no path"},
		{work.Block{Block: work.BlockPlace, Actions: []work.BlockAction{{Action: work.ActionAddTo}}}, "offers no actions"},
	})
	if got := shows(t, work.BlockPlace, work.Block{}); got != "place=" {
		t.Errorf("shows %q", got)
	}
}
