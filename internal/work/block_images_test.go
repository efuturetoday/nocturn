package work_test

import (
	"testing"

	"github.com/efuturetoday/nocturn/internal/work"
)

func TestBlockImages(t *testing.T) {
	checkEntries(t, shapes, false, []blockCase{
		{work.Block{Block: work.BlockImages}, ""},
		{work.Block{Block: work.BlockImages, Path: "/texts"}, ""},
		{work.Block{Block: work.BlockImages, Path: "/text"}, ""},
		{work.Block{Block: work.BlockImages, Path: "/count"}, "not a string or a list of strings"},
		{work.Block{Block: work.BlockImages, Path: "/nowhere"}, "not a string or a list of strings"},
		{work.Block{Block: work.BlockImages, Facts: []work.Fact{{Label: "x", Path: "/text"}}}, "takes no facts"},
	})
	checkEntries(t, nil, false, []blockCase{{work.Block{Block: work.BlockImages, Path: "/texts"}, "holds no data"}})
	checkData(t, work.Block{Block: work.BlockImages, Path: "/v"}, map[string]string{
		`{}`: "", `{"v":"ref"}`: "", `{"v":["a","b"]}`: "", `{"v":[1]}`: "data/v: want a string or a list of strings",
	})
	if got := shows(t, work.BlockImages, work.Block{}); got != "attachments=" {
		t.Errorf("shows %q", got)
	}
	if got := shows(t, work.BlockImages, work.Block{Path: "/pics", Label: "Pictures"}); got != "data/pics=Pictures" {
		t.Errorf("shows %q", got)
	}
}
