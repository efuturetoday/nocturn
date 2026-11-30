package work_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/work"
)

// shapes is data of every shape a block reads, for the block tests: a type of one block over it.
var shapes = agentkit.Object(
	agentkit.Prop("text", agentkit.String("one string")),
	agentkit.Prop("texts", agentkit.Array(agentkit.String("a string"), "strings")),
	agentkit.Prop("count", agentkit.Integer("a number")),
	agentkit.Prop("flag", agentkit.Bool("yes or no")),
	agentkit.Prop("entries", agentkit.Array(agentkit.Object(
		agentkit.Prop("text", agentkit.String("an entry")),
		agentkit.Prop("done", agentkit.Bool("ticked")),
	).Require("text"), "entries")),
)

// blockCase is one entry of a layout and what CheckLayout says of it: nothing (want ""), or an error
// that holds want.
type blockCase struct {
	entry work.Block
	want  string
}

// checkEntries runs each case as the one block of a type over shapes (or no data, with schema nil).
func checkEntries(t *testing.T, schema *agentkit.Schema, parked bool, cases []blockCase) {
	t.Helper()
	for _, c := range cases {
		ty := work.Type{Name: "thing", Schema: schema, Parked: parked, Layout: []work.Block{c.entry}}
		err := work.CheckLayout(ty)
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%+v: %v", c.entry, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%+v: err = %v, want %q", c.entry, err, c.want)
		}
	}
}

// checkData validates each data against a type of the one block b over a schema that takes anything
// at every path, so what refuses it is the block.
func checkData(t *testing.T, b work.Block, data map[string]string) {
	t.Helper()
	loose := agentkit.Object(
		agentkit.Prop("v", &agentkit.Schema{}),
		agentkit.Prop("w", &agentkit.Schema{}),
	)
	ty := work.Type{Name: "thing", Schema: loose, Layout: []work.Block{b}}
	for raw, want := range data {
		err := work.Validate(ty, json.RawMessage(raw))
		switch {
		case want == "" && err != nil:
			t.Errorf("%s: %v", raw, err)
		case want != "" && (err == nil || !strings.Contains(err.Error(), want)):
			t.Errorf("%s: err = %v, want %q", raw, err, want)
		}
	}
}

// shows is what kind name's entry b shows, as "key=label" words.
func shows(t *testing.T, name string, b work.Block) string {
	t.Helper()
	k, ok := work.BlockKindOf(name)
	if !ok {
		t.Fatalf("no block %q", name)
	}
	var out []string
	for _, s := range k.Shows(b) {
		out = append(out, s.Key+"="+s.Label)
	}
	return strings.Join(out, " ")
}
