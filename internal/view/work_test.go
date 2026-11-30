package view_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/internal/inbox"
	"github.com/efuturetoday/nocturn/internal/view"
	"github.com/efuturetoday/nocturn/internal/work"
)

// An item's time is RFC3339 with its offset, so a device in another zone shows the instant the daemon
// meant, and the lists the app iterates are [] when empty, never null.
func TestWorkItemOnTheWire(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skipf("no tzdata: %v", err)
	}
	s := work.New(work.Builtins())
	it, err := s.Create(work.Item{
		Title: "Dentist", Type: work.TypeTask, Status: work.StatusOpen, Assignee: work.Owner,
		Remind: &work.Reminder{At: time.Date(2026, 12, 4, 9, 30, 0, 0, berlin)},
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(view.WorkItemOf(it))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"remindAt":"2026-12-04T09:30:00+01:00"`, `"attachments":[]`, `"status":"open"`, `"type":"task"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("%s lacks %s", b, want)
		}
	}
	if strings.Contains(string(b), `"call"`) || strings.Contains(string(b), `"expires"`) {
		t.Errorf("a task carries a draft's fields: %s", b)
	}
}

func TestWorkTypesCarryTheirLayout(t *testing.T) {
	types := view.WorkTypes(work.Builtins())
	var recipe view.WorkType
	for _, ty := range types {
		if ty.Name == work.TypeRecipe {
			recipe = ty
		}
	}
	if !recipe.Card || len(recipe.Layout) == 0 || len(recipe.Schema) == 0 {
		t.Fatalf("recipe = %+v", recipe)
	}
	found := false
	for _, b := range recipe.Layout {
		if b.Block == work.BlockChecklist && len(b.Actions) == 1 && b.Actions[0].Action == "addTo" {
			found = true
		}
	}
	if !found {
		t.Fatal("the recipe's checklist offers no addTo")
	}
}

// What waits on the owner is on top and never read; what popped has a read state; a popped item that
// also waits is shown once, as waiting.
func TestWorkInboxSources(t *testing.T) {
	s := work.New(work.Builtins())
	q, _ := s.Create(work.Item{Title: "Which address?", Type: work.TypeQuestion, Status: work.StatusWaiting, Assignee: work.Owner})
	popped := work.Item{Title: "Dentist", Type: work.TypeTask, Status: work.StatusOpen, Assignee: work.Owner, Remind: &work.Reminder{At: time.Now().Add(-time.Hour)}}
	popped, _ = s.Create(popped)
	if _, err := s.Update(popped.ID, "", func(it *work.Item) error { it.Remind.Popped = time.Now(); return nil }); err != nil {
		t.Fatal(err)
	}
	both := work.Item{Title: "Both", Type: work.TypeQuestion, Status: work.StatusWaiting, Assignee: work.Owner, Remind: &work.Reminder{At: time.Now().Add(-time.Hour)}}
	both, _ = s.Create(both)
	if _, err := s.Update(both.ID, "", func(it *work.Item) error { it.Remind.Popped = time.Now(); return nil }); err != nil {
		t.Fatal(err)
	}

	box := inbox.NewBox()
	box.Add("work", view.WaitingWork(s))
	box.Add("remind", view.PoppedWork(s))
	got, err := box.Items(inbox.Viewer{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("inbox = %+v, want 3 items", got)
	}
	if !got[0].Waiting || !got[1].Waiting || got[2].ID != "remind:"+popped.ID || got[2].Read {
		t.Fatalf("order and states = %+v", got)
	}
	if d, ok := got[2].Detail.(view.WorkDetail); !ok || d.ItemID != popped.ID {
		t.Fatalf("detail = %#v", got[2].Detail)
	}
	_ = q
	if err := box.MarkRead("remind:" + popped.ID); err != nil {
		t.Fatal(err)
	}
	got, _ = box.ItemsOf(inbox.Viewer{}, "remind")
	if len(got) != 1 || !got[0].Read {
		t.Fatalf("after marking read = %+v", got)
	}
}
