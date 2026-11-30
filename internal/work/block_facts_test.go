package work_test

import (
	"testing"

	"github.com/efuturetoday/nocturn/internal/work"
)

func TestBlockFacts(t *testing.T) {
	fact := func(path string) []work.Fact { return []work.Fact{{Label: "It", Path: path}} }
	checkEntries(t, shapes, false, []blockCase{
		{work.Block{Block: work.BlockFacts, Facts: fact("/text")}, ""},
		{work.Block{Block: work.BlockFacts, Facts: fact("/count")}, ""},
		{work.Block{Block: work.BlockFacts}, "has no facts"},
		{work.Block{Block: work.BlockFacts, Facts: fact("/texts")}, "facts/0: path /texts: the data there is not a string or a number"},
		{work.Block{Block: work.BlockFacts, Facts: []work.Fact{{Path: "/text"}}}, "facts/0: no label"},
		{work.Block{Block: work.BlockFacts, Facts: fact("")}, "facts/0: needs a path"},
		{work.Block{Block: work.BlockFacts, Path: "/text", Facts: fact("/text")}, "takes no path"},
		{work.Block{Block: work.BlockFacts, Label: "Facts", Facts: fact("/text")}, "takes no label"},
	})
	checkData(t, work.Block{Block: work.BlockFacts, Facts: []work.Fact{{Label: "V", Path: "/v"}, {Label: "W", Path: "/w"}}}, map[string]string{
		`{"v":"30 min","w":4}`: "", `{}`: "", `{"w":[1]}`: "data/w: want a string or a number",
	})
	if got := shows(t, work.BlockFacts, work.Block{Facts: []work.Fact{{Label: "Time", Path: "/t"}, {Label: "Yield", Path: "/y"}}}); got != "data/t=Time data/y=Yield" {
		t.Errorf("shows %q", got)
	}
}
