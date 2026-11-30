package view_test

import (
	"encoding/json"
	"testing"

	"github.com/efuturetoday/nocturn/internal/view"
	"github.com/efuturetoday/nocturn/internal/work"
)

// A recipe made vegan in a chat: its revisions read newest first, the change names its field by the
// layout's label and shows the ingredients before and after as lines, the newest is the current one,
// and each carries the item as it read then, for the type's layout.
func TestWorkRevisionsOf(t *testing.T) {
	s := work.New(work.Builtins())
	data := func(a, b string) json.RawMessage {
		raw, _ := json.Marshal(map[string]any{"ingredients": []map[string]any{{"text": a, "done": true}, {"text": b}}, "steps": []string{"mix"}})
		return raw
	}
	it, err := s.Create(work.Item{Title: "Pancakes", Type: work.TypeRecipe, Data: data("milk", "eggs"), By: work.Owner})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(it.ID, "chat:c1", func(it *work.Item) error {
		it.Data = data("oat milk", "flax")
		it.History = append(it.History, work.Change{Note: "made it vegan"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	revs, err := view.WorkRevisionsOf(s, it.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(revs) != 2 || revs[0].Rev != 2 || revs[1].Rev != 1 {
		t.Fatalf("revisions = %+v", revs)
	}
	now, made := revs[0], revs[1]
	if !now.Current || made.Current || now.ByLabel != "Assistant" || made.ByLabel != "You" || now.Note != "made it vegan" {
		t.Fatalf("who and which = %+v / %+v", now, made)
	}
	if now.Summary != "Ingredients" || made.Summary != "Made" || made.Changes == nil || len(made.Changes) != 0 {
		t.Fatalf("summaries = %q / %q, %v", now.Summary, made.Summary, made.Changes)
	}
	want := view.WorkFieldChange{Field: "data/ingredients", Label: "Ingredients", Old: "milk · done\neggs", New: "oat milk · done\nflax"}
	if len(now.Changes) != 1 || now.Changes[0] != want {
		t.Fatalf("changes = %+v", now.Changes)
	}
	if string(made.Item.Data) != string(data("milk", "eggs")) || made.Item.ID != it.ID || made.Item.Type != work.TypeRecipe || made.Item.History == nil {
		t.Fatalf("the item as made = %+v", made.Item)
	}
	if _, err := view.WorkRevisionsOf(s, "w-none"); err == nil {
		t.Fatal("an unknown item had revisions")
	}
}
