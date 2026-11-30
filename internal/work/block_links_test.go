package work_test

import (
	"testing"

	"github.com/efuturetoday/nocturn/internal/work"
)

func TestBlockLinks(t *testing.T) {
	checkEntries(t, shapes, false, []blockCase{
		{work.Block{Block: work.BlockLinks, Path: "/text", Label: "Source"}, ""},
		{work.Block{Block: work.BlockLinks, Path: "/texts"}, ""},
		{work.Block{Block: work.BlockLinks}, "needs a path"},
		{work.Block{Block: work.BlockLinks, Path: "/flag"}, "not a string or a list of strings"},
	})
	checkData(t, work.Block{Block: work.BlockLinks, Path: "/v"}, map[string]string{
		`{"v":"https://example.com"}`: "", `{"v":true}`: "data/v: want a string or a list of strings",
	})
	if got := shows(t, work.BlockLinks, work.Block{Path: "/url", Label: "Source"}); got != "data/url=Source" {
		t.Errorf("shows %q", got)
	}
}
