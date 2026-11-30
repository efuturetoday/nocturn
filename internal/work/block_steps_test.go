package work_test

import (
	"testing"

	"github.com/efuturetoday/nocturn/internal/work"
)

func TestBlockSteps(t *testing.T) {
	checkEntries(t, shapes, false, []blockCase{
		{work.Block{Block: work.BlockSteps, Path: "/texts", Label: "Steps"}, ""},
		{work.Block{Block: work.BlockSteps}, "needs a path"},
		{work.Block{Block: work.BlockSteps, Path: "/entries"}, "not a string or a list of strings"},
		{work.Block{Block: work.BlockSteps, Path: "texts"}, "no JSON pointer"},
		{work.Block{Block: work.BlockSteps, Path: "/texts", Actions: []work.BlockAction{{Action: work.ActionAddTo}}}, "offers no actions"},
	})
	checkData(t, work.Block{Block: work.BlockSteps, Path: "/v"}, map[string]string{
		`{"v":["Whisk","Fry"]}`: "", `{"v":[{"text":"Whisk"}]}`: "data/v: want a string or a list of strings",
	})
	if got := shows(t, work.BlockSteps, work.Block{Path: "/steps", Label: "Steps"}); got != "data/steps=Steps" {
		t.Errorf("shows %q", got)
	}
}
