package work_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/internal/work"
)

// open is a store on disk in a fresh folder, and that folder.
func open(t *testing.T) (*work.Store, string) {
	t.Helper()
	dir := t.TempDir()
	s, err := work.Open(filepath.Join(dir, "work.json"), work.Builtins())
	if err != nil {
		t.Fatal(err)
	}
	return s, dir
}

func revisions(t *testing.T, s *work.Store, id string) []work.Revision {
	t.Helper()
	revs, err := s.Revisions(id)
	if err != nil {
		t.Fatal(err)
	}
	return revs
}

func recipe(t *testing.T, s *work.Store, ingredients ...string) work.Item {
	t.Helper()
	entries := make([]map[string]any, 0, len(ingredients))
	for _, i := range ingredients {
		entries = append(entries, map[string]any{"text": i})
	}
	data, _ := json.Marshal(map[string]any{"ingredients": entries, "steps": []string{"mix", "bake"}})
	it, err := s.Create(work.Item{Title: "Pancakes", Type: work.TypeRecipe, Data: data, By: "chat:c1"})
	if err != nil {
		t.Fatal(err)
	}
	return it
}

// A change of content writes a revision beside work.json, with the item as made before it; a change
// of the workflow alone writes none.
func TestRevisions_ContentChangesAreKeptStatusIsNot(t *testing.T) {
	s, dir := open(t)
	it, err := s.Create(task("Dentist at 10"))
	if err != nil {
		t.Fatal(err)
	}
	if revs := revisions(t, s, it.ID); len(revs) != 1 || revs[0].Rev != 1 || revs[0].Content.Title != "Dentist at 10" || revs[0].By != work.Owner {
		t.Fatalf("an item never changed = %+v", revs)
	}
	if _, err := s.Update(it.ID, "chat:c1", func(it *work.Item) error { it.Status = work.StatusDone; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "work-revisions", it.ID+".jsonl")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a status change wrote a revision: %v", err)
	}
	if _, err := s.Update(it.ID, "chat:c1", func(it *work.Item) error {
		it.Title = "Dentist at 11"
		it.History = append(it.History, work.Change{Note: "moved to 11"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	again, err := work.Open(filepath.Join(dir, "work.json"), work.Builtins())
	if err != nil {
		t.Fatal(err)
	}
	revs := revisions(t, again, it.ID)
	if len(revs) != 2 || revs[0].Content.Title != "Dentist at 10" || revs[1].Content.Title != "Dentist at 11" {
		t.Fatalf("revisions = %+v", revs)
	}
	if r := revs[1]; r.Rev != 2 || r.By != "chat:c1" || r.Note != "moved to 11" || !slices.Equal(r.Changed, []string{"title"}) {
		t.Fatalf("the change's revision = %+v", r)
	}
	info, err := os.Stat(filepath.Join(dir, "work-revisions", it.ID+".jsonl"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("revision file: %v, %v", info, err)
	}
	if body, _ := os.ReadFile(filepath.Join(dir, "work.json")); strings.Contains(string(body), "Dentist at 10") {
		t.Fatal("an old version is in work.json")
	}
}

// Data is compared as JSON and field by field: a respaced object is no change, a changed field is
// named by its key.
func TestRevisions_DataChangesAreNamedByField(t *testing.T) {
	s := work.New(work.Builtins())
	it := recipe(t, s, "milk", "eggs")
	respaced := json.RawMessage(strings.ReplaceAll(string(it.Data), ",", " , "))
	if _, err := s.Update(it.ID, work.Owner, func(it *work.Item) error { it.Data = respaced; return nil }); err != nil {
		t.Fatal(err)
	}
	if revs := revisions(t, s, it.ID); len(revs) != 1 {
		t.Fatalf("respaced data wrote a revision: %+v", revs)
	}
	vegan := recipe(t, s, "oat milk", "flax").Data
	if _, err := s.Update(it.ID, "chat:c1", func(it *work.Item) error { it.Data = vegan; it.Place = "Kitchen"; return nil }); err != nil {
		t.Fatal(err)
	}
	revs := revisions(t, s, it.ID)
	if got := revs[len(revs)-1].Changed; !slices.Equal(got, []string{"data/ingredients", "place"}) {
		t.Fatalf("changed = %v", got)
	}
	ty, _ := work.Builtins().Type(work.TypeRecipe)
	if got := ty.FieldLabel("data/ingredients"); got != "Ingredients" {
		t.Errorf("label of a checklist's field = %q", got)
	}
	if got := ty.FieldLabel("data/totalTime"); got != "Time" {
		t.Errorf("label of a fact's field = %q", got)
	}
	if got := ty.FieldLabel("data/description"); got != "Description" {
		t.Errorf("label of an unlabelled field = %q", got)
	}
	if got := ty.FieldLabel("body"); got != "Notes" {
		t.Errorf("label of the body = %q", got)
	}
}

// A restore writes the old content as the newest revision, noted, and leaves the workflow and every
// revision before it as they were; restoring what the item says now and restoring a draft are
// refused.
func TestRevisions_RestoreAppends(t *testing.T) {
	s := work.New(work.Builtins())
	it := recipe(t, s, "milk", "eggs")
	vegan := recipe(t, s, "oat milk", "flax").Data
	if _, err := s.Update(it.ID, "chat:c1", func(it *work.Item) error {
		it.Data, it.Title = vegan, "Vegan pancakes"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Restore(it.ID, 1, work.Owner)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Pancakes" || !strings.Contains(string(got.Data), "eggs") {
		t.Fatalf("restored = %+v", got)
	}
	revs := revisions(t, s, it.ID)
	if len(revs) != 3 || revs[1].Content.Title != "Vegan pancakes" {
		t.Fatalf("revisions = %+v", revs)
	}
	if r := revs[2]; r.Rev != 3 || r.Note != "restored rev 1" || r.By != work.Owner || r.Content.Title != "Pancakes" {
		t.Fatalf("the restore's revision = %+v", r)
	}
	if h := got.History[len(got.History)-1]; h.Note != "restored rev 1" {
		t.Fatalf("history = %+v", got.History)
	}
	if _, err := s.Restore(it.ID, 3, work.Owner); !errors.Is(err, work.ErrCurrent) {
		t.Fatalf("restoring the current content = %v", err)
	}
	if _, err := s.Restore(it.ID, 9, work.Owner); !errors.Is(err, work.ErrNoRevision) {
		t.Fatalf("restoring a revision there is not = %v", err)
	}
	if _, err := s.Restore(it.ID, 2, work.Owner); err != nil {
		t.Fatalf("the replaced version cannot be restored again: %v", err)
	}

	d, err := s.Create(work.Item{Title: "mail_send · a@b.example", Type: work.TypeDraft, Status: work.StatusWaiting, Assignee: work.Owner,
		Call: &work.Call{Tool: "mail_send", Args: "{}", Kind: "mail.send", Holder: "agent:mail", Run: "r1"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(d.ID, work.Owner, func(it *work.Item) error { it.Body = "edited"; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Restore(d.ID, 1, work.Owner); !errors.Is(err, work.ErrParked) {
		t.Fatalf("restoring a draft = %v", err)
	}
}

// An item keeps its last RevisionCap revisions; their numbers go on counting.
func TestRevisions_Capped(t *testing.T) {
	s, _ := open(t)
	it, err := s.Create(task("v0"))
	if err != nil {
		t.Fatal(err)
	}
	const changes = work.RevisionCap + 10
	for i := 1; i <= changes; i++ {
		if _, err := s.Update(it.ID, work.Owner, func(it *work.Item) error { it.Body = strings.Repeat("x", i); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	revs := revisions(t, s, it.ID)
	if len(revs) != work.RevisionCap || revs[len(revs)-1].Rev != changes+1 || revs[0].Rev != changes+2-work.RevisionCap {
		t.Fatalf("kept %d revisions, %d to %d", len(revs), revs[0].Rev, revs[len(revs)-1].Rev)
	}
	if _, err := s.Restore(it.ID, 1, work.Owner); !errors.Is(err, work.ErrNoRevision) {
		t.Fatalf("restoring past the cap = %v", err)
	}
}

// A file a revision still shows is held, though the item no longer carries it; a revision file that
// cannot be read holds everything (an error), never nothing.
func TestRevisions_HoldTheirAttachments(t *testing.T) {
	s, dir := open(t)
	it := task("letter")
	it.Attachments = []work.Attachment{{Ref: "aa", MIME: "image/jpeg"}}
	it, err := s.Create(it)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(it.ID, work.Owner, func(it *work.Item) error { it.Attachments = nil; return nil }); err != nil {
		t.Fatal(err)
	}
	refs, err := s.Refs()
	if err != nil || !refs["aa"] {
		t.Fatalf("refs = %v, %v", refs, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "work-revisions", it.ID+".jsonl"), []byte("{torn"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Refs(); err == nil {
		t.Fatal("unreadable revisions held nothing")
	}
}
