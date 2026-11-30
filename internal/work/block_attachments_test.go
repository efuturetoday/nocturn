package work_test

import (
	"testing"

	"github.com/efuturetoday/nocturn/internal/work"
)

func TestBlockAttachments(t *testing.T) {
	checkEntries(t, nil, false, []blockCase{
		{work.Block{Block: work.BlockAttachments}, ""},
		{work.Block{Block: work.BlockAttachments, Path: "/files"}, "takes no path"},
		{work.Block{Block: work.BlockAttachments, Facts: []work.Fact{{Label: "x", Path: "/y"}}}, "takes no facts"},
	})
	if got := shows(t, work.BlockAttachments, work.Block{Label: "Files"}); got != "attachments=Files" {
		t.Errorf("shows %q", got)
	}
}
