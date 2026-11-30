package work_test

import (
	"testing"

	"github.com/efuturetoday/nocturn/internal/work"
)

func TestBlockMarkdown(t *testing.T) {
	checkEntries(t, shapes, false, []blockCase{
		{work.Block{Block: work.BlockMarkdown}, ""},
		{work.Block{Block: work.BlockMarkdown, Path: "/text", Label: "About"}, ""},
		{work.Block{Block: work.BlockMarkdown, Path: "/texts"}, "not a string"},
		{work.Block{Block: work.BlockMarkdown, Facts: []work.Fact{{Label: "x", Path: "/text"}}}, "takes no facts"},
	})
	checkEntries(t, nil, false, []blockCase{{work.Block{Block: work.BlockMarkdown}, ""}})
	checkData(t, work.Block{Block: work.BlockMarkdown, Path: "/v"}, map[string]string{
		`{"v":"**hi**"}`: "", `{}`: "", `{"v":["a"]}`: "data/v: want a string",
	})
	if got := shows(t, work.BlockMarkdown, work.Block{Label: "Notes"}); got != "body=Notes" {
		t.Errorf("shows %q", got)
	}
	if got := shows(t, work.BlockMarkdown, work.Block{Path: "/description"}); got != "data/description=" {
		t.Errorf("shows %q", got)
	}
}
