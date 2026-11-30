package work_test

import (
	"testing"

	"github.com/efuturetoday/nocturn/internal/work"
)

func TestBlockCall(t *testing.T) {
	checkEntries(t, nil, true, []blockCase{
		{work.Block{Block: work.BlockCall}, ""},
		{work.Block{Block: work.BlockCall, Path: "/args"}, "takes no path"},
	})
	checkEntries(t, nil, false, []blockCase{{work.Block{Block: work.BlockCall}, "a thing parks no call to show"}})
	if got := shows(t, work.BlockCall, work.Block{}); got != "" {
		t.Errorf("a parked call is no content, shows %q", got)
	}
}
