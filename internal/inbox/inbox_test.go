package inbox_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/internal/inbox"
)

func open(t *testing.T) (*inbox.Log, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "inbox.json")
	l, err := inbox.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return l, path
}

func TestLog_NewestFirstAndReadStateSurviveARestart(t *testing.T) {
	l, path := open(t)
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	a, _ := l.Add(inbox.Entry{Kind: "note", At: t0, Title: "old"})
	b, _ := l.Add(inbox.Entry{Kind: "note", At: t0.Add(time.Hour), Title: "new", Data: json.RawMessage(`{"any":"thing"}`)})
	if a.ID == "" || a.ID == b.ID {
		t.Fatalf("ids %q %q", a.ID, b.ID)
	}
	if n, err := l.MarkRead("note", b.ID, "nobody"); err != nil || n != 1 {
		t.Fatalf("MarkRead = %d, %v, want 1: an id it does not hold is no error", n, err)
	}

	again, err := inbox.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got := again.List("note")
	if len(got) != 2 || got[0].Title != "new" || !got[0].Read || got[1].Title != "old" || got[1].Read {
		t.Fatalf("after reopen: %+v", got)
	}
	var data map[string]string
	if err := json.Unmarshal(got[0].Data, &data); err != nil || data["any"] != "thing" {
		t.Errorf("data = %s (%v), want the producer's own, as it was handed over", got[0].Data, err)
	}
	if n, _ := again.MarkRead("note"); n != 1 {
		t.Errorf("marking every note read changed %d, want the one unread", n)
	}
	if n, _ := again.MarkRead("note"); n != 0 {
		t.Errorf("marking again changed %d, want 0", n)
	}
}

// A kind is the producer's own: what one lists and marks, another does not see.
func TestLog_KindsAreApart(t *testing.T) {
	l, _ := open(t)
	x, _ := l.Add(inbox.Entry{Kind: "x"})
	l.Add(inbox.Entry{Kind: "y"})
	if got := l.List("x"); len(got) != 1 || got[0].ID != x.ID {
		t.Fatalf("x = %+v", got)
	}
	if n, _ := l.MarkRead("y", x.ID); n != 0 {
		t.Errorf("marking an x entry as y changed %d", n)
	}
	if n, _ := l.MarkRead("y"); n != 1 || l.List("x")[0].Read {
		t.Errorf("marking every y changed %d, or reached x", n)
	}
}

func TestLog_KeepsTheLatestLimit(t *testing.T) {
	l, _ := open(t)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range inbox.Limit + 5 {
		l.Add(inbox.Entry{Kind: "note", At: base.Add(time.Duration(i) * time.Minute), Title: strconv.Itoa(i)})
	}
	got := l.List("note")
	if len(got) != inbox.Limit || got[0].Title != strconv.Itoa(inbox.Limit+4) || got[len(got)-1].Title != "5" {
		t.Fatalf("len %d, first %q, last %q", len(got), got[0].Title, got[len(got)-1].Title)
	}
}

func TestLog_AddHookRunsOnAddOnly(t *testing.T) {
	l, _ := open(t)
	var n atomic.Int32
	l.OnAdd(func() { n.Add(1) })
	e, _ := l.Add(inbox.Entry{Kind: "note"})
	l.MarkRead("note", e.ID) // a mark is the box's to announce
	if n.Load() != 1 {
		t.Errorf("hook ran %d times, want 1 (the add)", n.Load())
	}
}

func TestOpen_RefusesWhatItCannotRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "inbox.json")
	for name, body := range map[string]string{"garbage": "{", "another version": `{"version":9,"entries":[]}`} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := inbox.Open(path); err == nil {
			t.Errorf("%s: opened, want an error: a corrupt log is not written over", name)
		}
	}
}
