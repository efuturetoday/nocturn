package work_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/work"
)

// The model refines an item, reads its history and puts the first version back; the restore is the
// newest revision, by the holder that asked for it.
func TestHistoryAndRestoreTools(t *testing.T) {
	s := work.New(work.Builtins())
	ts := tools(t, s, env())
	chat := as(permtree.InChat("c1"))
	made, err := call(t, ts[work.ToolCreate], chat, `{"title":"Dentist","body":"at 10"}`)
	if err != nil {
		t.Fatal(err)
	}
	id := made["id"].(string)
	if _, err := call(t, ts[work.ToolUpdate], chat, `{"id":"`+id+`","body":"at 11","note":"moved to 11"}`); err != nil {
		t.Fatal(err)
	}

	out, err := ts[work.ToolHistory].Call(chat, `{"id":"`+id+`"}`)
	if err != nil {
		t.Fatal(err)
	}
	var lines []struct {
		Rev     int      `json:"rev"`
		By      string   `json:"by"`
		Note    string   `json:"note"`
		Changed []string `json:"changed"`
	}
	if err := json.Unmarshal([]byte(out), &lines); err != nil || len(lines) != 2 || lines[0].Rev != 2 || lines[0].Note != "moved to 11" ||
		lines[0].By != "chat:c1" || len(lines[0].Changed) != 1 || lines[0].Changed[0] != "body" {
		t.Fatalf("history = %s (%v)", out, err)
	}
	old, err := call(t, ts[work.ToolHistory], chat, `{"id":"`+id+`","rev":1}`)
	if err != nil || old["body"] != "at 10" {
		t.Fatalf("rev 1 = %v, %v", old, err)
	}

	got, err := call(t, ts[work.ToolRestore], chat, `{"id":"`+id+`","rev":1}`)
	if err != nil || got["body"] != "at 10" {
		t.Fatalf("restored = %v, %v", got, err)
	}
	revs, _ := s.Revisions(id)
	if r := revs[len(revs)-1]; r.Rev != 3 || r.Note != "restored rev 1" || r.By != "chat:c1" {
		t.Fatalf("restore's revision = %+v", r)
	}
	if _, err := ts[work.ToolRestore].Call(chat, `{"id":"`+id+`"}`); err == nil || !strings.Contains(err.Error(), "rev") {
		t.Fatalf("a restore without a rev = %v", err)
	}
}

// An agent reads and restores only the items it sees, as for every other work tool.
func TestHistoryTools_AnAgentSeesOnlyItsOwn(t *testing.T) {
	s := work.New(work.Builtins())
	it, err := s.Create(task("The owner's own"))
	if err != nil {
		t.Fatal(err)
	}
	ts := tools(t, s, env())
	for _, name := range []string{work.ToolHistory, work.ToolRestore} {
		if _, err := ts[name].Call(as(permtree.Agent("mail")), `{"id":"`+it.ID+`","rev":1}`); err == nil || !strings.Contains(err.Error(), "no work item") {
			t.Errorf("%s of an item the agent does not see = %v", name, err)
		}
	}
}

// What a revision keeps reaches the model from the content's fields, not from words kept beside them.
func TestHistoryToolsDescribeTheContentFields(t *testing.T) {
	ts := tools(t, work.New(work.Builtins()), env())
	for _, name := range []string{work.ToolHistory, work.ToolRestore} {
		desc := ts[name].Spec().Description
		for _, key := range work.ContentKeys() {
			if !strings.Contains(desc, key) {
				t.Errorf("%s does not name %q: %s", name, key, desc)
			}
		}
	}
}
