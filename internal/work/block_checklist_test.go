package work_test

import (
	"testing"

	"github.com/efuturetoday/nocturn/internal/work"
)

func TestBlockChecklist(t *testing.T) {
	addTo := []work.BlockAction{{Action: work.ActionAddTo, Collection: "Shopping list", Label: "Add"}}
	checkEntries(t, shapes, false, []blockCase{
		{work.Block{Block: work.BlockChecklist, Path: "/entries", Actions: addTo}, ""},
		{work.Block{Block: work.BlockChecklist, Path: "/texts"}, ""},
		{work.Block{Block: work.BlockChecklist}, "needs a path"},
		{work.Block{Block: work.BlockChecklist, Path: "/text"}, "not a list of entries"},
		{work.Block{Block: work.BlockChecklist, Path: "/entries", Actions: []work.BlockAction{{Action: "mail", Collection: "x", Label: "y"}}}, `"mail" is no action of a checklist`},
		{work.Block{Block: work.BlockChecklist, Path: "/entries", Actions: []work.BlockAction{{Action: work.ActionAddTo}}}, "needs a collection and a label"},
	})
	checkData(t, work.Block{Block: work.BlockChecklist, Path: "/v"}, map[string]string{
		`{"v":[{"text":"eggs","done":true},{"text":"milk"},"salt"]}`: "",
		`{"v":[{"done":true}]}`:              "data/v: want a list of entries",
		`{"v":[{"text":"eggs","done":"y"}]}`: "data/v: want a list of entries",
		`{"v":"eggs"}`:                       "data/v: want a list of entries",
	})
	if got := shows(t, work.BlockChecklist, work.Block{Path: "/ingredients", Label: "Ingredients"}); got != "data/ingredients=Ingredients" {
		t.Errorf("shows %q", got)
	}
}
