package work_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/efuturetoday/nocturn/internal/work"
)

func task(title string) work.Item {
	return work.Item{Title: title, Type: work.TypeTask, Status: work.StatusOpen, Assignee: work.Owner, By: work.Owner}
}

func TestStore_PersistsVersionedAndAtomic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "work.json")
	s, err := work.Open(path, work.Builtins())
	if err != nil {
		t.Fatal(err)
	}
	it, err := s.Create(task("Call the dentist"))
	if err != nil {
		t.Fatal(err)
	}
	if it.ID == "" || it.Created.IsZero() || len(it.History) != 1 || it.History[0].Status != work.StatusOpen {
		t.Fatalf("created item = %+v", it)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("perm = %o, want 0600", info.Mode().Perm())
	}
	var f struct {
		Version int         `json:"version"`
		Items   []work.Item `json:"items"`
	}
	data, _ := os.ReadFile(path)
	if err := json.Unmarshal(data, &f); err != nil || f.Version != 1 || len(f.Items) != 1 {
		t.Fatalf("file = %s (%v)", data, err)
	}
	again, err := work.Open(path, work.Builtins())
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := again.Get(it.ID); !ok || got.Title != "Call the dentist" {
		t.Fatalf("reopened = %+v, %v", got, ok)
	}
}

func TestStore_RefusesWhatItCannotRead(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{"garbled": "{not json", "future": `{"version":9,"items":[]}`} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(dir, name+".json")
			if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := work.Open(path, work.Builtins()); err == nil {
				t.Fatal("an unreadable store opened")
			}
			if data, _ := os.ReadFile(path); string(data) != body {
				t.Fatal("the unreadable file was written over")
			}
		})
	}
}

func TestStore_RefusesInvalidItems(t *testing.T) {
	s := work.New(work.Builtins())
	bad := []work.Item{
		{Title: "x", Type: "chore", Status: work.StatusOpen, Assignee: work.Owner},
		{Title: "x", Type: work.TypeTask, Status: "later", Assignee: work.Owner},
		{Title: "x", Type: work.TypeTask, Status: work.StatusOpen, Assignee: "bob"},
		{Type: work.TypeTask, Status: work.StatusOpen, Assignee: work.Owner},
		{Title: "x", Type: work.TypeDraft, Status: work.StatusWaiting, Assignee: work.Owner},
	}
	for _, it := range bad {
		if _, err := s.Create(it); err == nil {
			t.Errorf("Create(%+v) succeeded", it)
		}
	}
	if len(s.List()) != 0 {
		t.Fatal("a refused item was kept")
	}
}

func TestStore_UpdateRecordsStatusAndNotifies(t *testing.T) {
	s := work.New(work.Builtins())
	changes := 0
	s.OnChange(func() { changes++ })
	it, _ := s.Create(task("a"))
	got, err := s.Update(it.ID, "chat:c1", func(it *work.Item) error { it.Status = work.StatusDone; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if last := got.History[len(got.History)-1]; last.Status != work.StatusDone || last.By != "chat:c1" {
		t.Fatalf("history = %+v", got.History)
	}
	if changes != 2 {
		t.Fatalf("OnChange ran %d times, want 2", changes)
	}
	if _, err := s.Update("w-none", "", func(*work.Item) error { return nil }); !errors.Is(err, work.ErrNotFound) {
		t.Fatalf("unknown id: %v", err)
	}
	refused := errors.New("no")
	if _, err := s.Update(it.ID, "", func(it *work.Item) error { it.Title = "changed"; return refused }); !errors.Is(err, refused) {
		t.Fatal(err)
	}
	if cur, _ := s.Get(it.ID); cur.Title != "a" {
		t.Fatal("a refused update changed the item")
	}
}

func draft() work.Item {
	return work.Item{
		Title: "mail_send · alice@example.com", Type: work.TypeDraft, Status: work.StatusWaiting, Assignee: work.Owner,
		Call: &work.Call{Tool: "mail_send", Args: `{"to":["alice@example.com"]}`, Holder: "agent:mail", Run: "r1"},
	}
}

func TestStore_ClaimTakesADraftOnce(t *testing.T) {
	s := work.New(work.Builtins())
	d, _ := s.Create(draft())
	got, err := s.Claim(d.ID, work.Owner, work.Approve)
	if err != nil || got.Status != work.StatusInProgress || got.Call.Answer != work.Approve {
		t.Fatalf("claim = %+v, %v", got, err)
	}
	if _, err := s.Claim(d.ID, work.Owner, work.Reject); !errors.Is(err, work.ErrNotWaiting) {
		t.Fatalf("second claim: %v", err)
	}
	other, _ := s.Create(task("not a draft"))
	if _, err := s.Claim(other.ID, work.Owner, work.Approve); !errors.Is(err, work.ErrNotWaiting) {
		t.Fatalf("claiming a task: %v", err)
	}
}

func TestStore_PopsAtItsTimeAndAgainAfterASnooze(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := work.New(work.Builtins())
		popped := make(chan work.Item, 4)
		s.Start(func(it work.Item) { popped <- it })
		defer s.Stop()

		it := task("Dentist")
		it.SetWhen(time.Now().Add(time.Hour))
		it, _ = s.Create(it)
		time.Sleep(time.Hour)
		synctest.Wait()
		select {
		case p := <-popped:
			if !p.Popped() || p.Status != work.StatusOpen {
				t.Fatalf("popped item = %+v", p)
			}
		default:
			t.Fatal("did not pop")
		}
		if cur, _ := s.Get(it.ID); !cur.Unread() {
			t.Fatal("a popped item reads as read")
		}
		if n, _ := s.MarkRead(); n != 1 {
			t.Fatalf("MarkRead changed %d", n)
		}
		// Snooze: a new time pops it again.
		if _, err := s.Update(it.ID, work.Owner, func(it *work.Item) error { it.SetWhen(time.Now().Add(time.Hour)); return nil }); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Hour)
		synctest.Wait()
		if len(popped) != 1 {
			t.Fatalf("after a snooze popped %d times, want 1", len(popped))
		}
	})
}

func TestStore_OverduePopsOnStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := work.New(work.Builtins())
		it := task("overdue")
		it.SetWhen(time.Now().Add(-time.Minute))
		if _, err := s.Create(it); err != nil {
			t.Fatal(err)
		}
		var n int
		s.Start(func(work.Item) { n++ })
		defer s.Stop()
		synctest.Wait()
		if n != 1 {
			t.Fatalf("overdue item popped %d times, want 1", n)
		}
	})
}

func TestStore_AParkedDraftExpiresAsDropped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := work.New(work.Builtins())
		s.Start(func(work.Item) {})
		defer s.Stop()
		d := draft()
		d.Call.Expires = time.Now().Add(24 * time.Hour)
		d, _ = s.Create(d)
		time.Sleep(24 * time.Hour)
		synctest.Wait()
		got, _ := s.Get(d.ID)
		if got.Status != work.StatusDropped || got.History[len(got.History)-1].Note == "" {
			t.Fatalf("after its time = %+v", got)
		}
	})
}

// An expired draft's run is told, by its timer: OnExpire hears of it.
func TestStore_AnExpiredDraftIsTold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := work.New(work.Builtins())
		var told []string
		s.OnExpire(func(it work.Item) { told = append(told, it.ID) })
		s.Start(func(work.Item) {})
		defer s.Stop()
		d := draft()
		d.Call.Expires = time.Now().Add(time.Hour)
		d, _ = s.Create(d)
		time.Sleep(time.Hour)
		synctest.Wait()
		if len(told) != 1 || told[0] != d.ID {
			t.Fatalf("told %v, want %s", told, d.ID)
		}
	})
}

// After downtime a draft past its time may be answered before its timer fires: the answer is
// refused, the draft dropped as expired and its run told.
func TestStore_ClaimRefusesAnExpiredDraft(t *testing.T) {
	s := work.New(work.Builtins())
	var told []work.Item
	s.OnExpire(func(it work.Item) { told = append(told, it) })
	d := draft()
	d.Call.Expires = time.Now().Add(-time.Minute)
	d, _ = s.Create(d)
	if _, err := s.Claim(d.ID, work.Owner, work.Approve); !errors.Is(err, work.ErrExpired) {
		t.Fatalf("claim = %v, want ErrExpired", err)
	}
	got, _ := s.Get(d.ID)
	if got.Status != work.StatusDropped || got.Call.Answer != "" || len(told) != 1 || told[0].ID != d.ID {
		t.Fatalf("after a late answer = %+v / %+v, told %d", got, got.Call, len(told))
	}
	if _, err := s.Claim(d.ID, work.Owner, work.Approve); !errors.Is(err, work.ErrNotWaiting) {
		t.Fatalf("a second claim = %v", err)
	}
}

// A draft left in progress by a process that ended between its claim and its result is dropped on
// the next open, never put back to wait: an approved call may have run already. A claim of this
// process is no such draft.
func TestStore_RecoverDropsADraftInterruptedWhileAnswered(t *testing.T) {
	path := filepath.Join(t.TempDir(), "work.json")
	s, err := work.Open(path, work.Builtins())
	if err != nil {
		t.Fatal(err)
	}
	d, _ := s.Create(draft())
	if _, err := s.Claim(d.ID, work.Owner, work.Approve); err != nil {
		t.Fatal(err)
	}
	if got := s.Recover(); len(got) != 0 {
		t.Fatalf("a live claim was recovered: %+v", got)
	}

	// The process ends here; the next one opens the file.
	again, err := work.Open(path, work.Builtins())
	if err != nil {
		t.Fatal(err)
	}
	got := again.Recover()
	if len(got) != 1 || got[0].ID != d.ID || got[0].Status != work.StatusDropped || got[0].Call.Err != work.Interrupted || got[0].Call.Answer != work.Approve {
		t.Fatalf("recovered %+v", got)
	}
	if cur, _ := again.Get(d.ID); cur.Status != work.StatusDropped {
		t.Fatalf("after recovery = %+v", cur)
	}
	if more := again.Recover(); len(more) != 0 {
		t.Fatalf("recovered twice: %+v", more)
	}
}

func TestStore_RefsAreWhatItemsHold(t *testing.T) {
	s := work.New(work.Builtins())
	it := task("letter")
	it.Attachments = []work.Attachment{{Ref: "aa", MIME: "image/jpeg"}, {Ref: "bb", MIME: "application/pdf"}}
	if _, err := s.Create(it); err != nil {
		t.Fatal(err)
	}
	if refs, err := s.Refs(); err != nil || !refs["aa"] || !refs["bb"] || len(refs) != 2 {
		t.Fatalf("refs = %v", refs)
	}
}

func TestMigrateReminders(t *testing.T) {
	dir := t.TempDir()
	legacy := filepath.Join(dir, "reminders.json")
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	body := `[{"id":"rem-1","fireAt":"2026-12-01T09:00:00Z","message":"Bring the referral letter","title":"Dentist","chatId":"c7"},
	          {"id":"rem-2","fireAt":"2026-12-02T09:00:00Z","message":"stretch"}]`
	if err := os.WriteFile(legacy, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := work.Open(filepath.Join(dir, "work.json"), work.Builtins())
	if err != nil {
		t.Fatal(err)
	}
	n, err := s.MigrateReminders(legacy)
	if err != nil || n != 2 {
		t.Fatalf("migrated %d, %v", n, err)
	}
	var dentist work.Item
	for _, it := range s.List() {
		if it.Title == "Dentist" {
			dentist = it
		}
	}
	if !dentist.When().Equal(at) || dentist.Body != "Bring the referral letter" || dentist.Link == nil || dentist.Link.ID != "c7" ||
		dentist.Assignee != work.Owner || dentist.Status != work.StatusOpen {
		t.Fatalf("migrated = %+v", dentist)
	}
	if _, err := os.Stat(legacy + ".migrated"); err != nil {
		t.Fatal("the old file was not kept aside")
	}
	if n, err := s.MigrateReminders(legacy); n != 0 || err != nil {
		t.Fatalf("second run = %d, %v", n, err)
	}
}
