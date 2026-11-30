package inbox_test

import (
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/internal/inbox"
)

// fakeSource is a source of fixed items; with read, it has a read state of its own.
type fakeSource struct {
	items []inbox.Item
	err   error
}

func (s *fakeSource) Items(inbox.Viewer) ([]inbox.Item, error) { return slices.Clone(s.items), s.err }

type fakeMarked struct {
	fakeSource
	marked [][]string
}

func (s *fakeMarked) MarkRead(ids ...string) (int, error) {
	s.marked = append(s.marked, ids)
	n := 0
	for i := range s.items {
		if !s.items[i].Read && (len(ids) == 0 || slices.Contains(ids, s.items[i].ID)) {
			s.items[i].Read = true
			n++
		}
	}
	return n, nil
}

// whoCanSee shows its one item only to a viewer that may enrol.
type whoCanSee struct{}

func (whoCanSee) Items(v inbox.Viewer) ([]inbox.Item, error) {
	if !v.Enrol {
		return nil, nil
	}
	return []inbox.Item{{ID: "j", Kind: "pairing", Waiting: true}}, nil
}

func ids(items []inbox.Item) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.ID
	}
	return out
}

// The box knows no kind: it names each source's items by the source, puts what waits on top and the
// rest newest first, and shows a viewer what its sources show that viewer.
func TestBox_GathersNamesAndOrders(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	b := inbox.NewBox()
	b.Add("log", &fakeMarked{fakeSource: fakeSource{items: []inbox.Item{
		{ID: "old", Kind: "notify", At: t0}, {ID: "new", Kind: "approval", At: t0.Add(3 * time.Hour)},
	}}})
	b.Add("asks", &fakeSource{items: []inbox.Item{{ID: "w", Kind: "approval", At: t0.Add(time.Minute), Waiting: true}}})
	b.Add("runs", &fakeMarked{fakeSource: fakeSource{items: []inbox.Item{{ID: "r", Kind: "run", At: t0.Add(time.Hour), Read: true}}}})
	b.Add("joins", whoCanSee{})

	got, err := b.Items(inbox.Viewer{Enrol: true})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"asks:w", "joins:j", "log:new", "runs:r", "log:old"}; !slices.Equal(ids(got), want) {
		t.Errorf("ids = %v, want %v", ids(got), want)
	}
	if n := inbox.Unread(got); n != 4 {
		t.Errorf("unread = %d, want 4: what waits counts, what was read does not", n)
	}
	if got, _ := b.Items(inbox.Viewer{}); slices.Contains(ids(got), "joins:j") {
		t.Errorf("a viewer that may not enrol was shown %v", ids(got))
	}
	if got, _ := b.ItemsOf(inbox.Viewer{}, "log"); !slices.Equal(ids(got), []string{"log:new", "log:old"}) {
		t.Errorf("one source = %v", ids(got))
	}
	if got, err := b.ItemsOf(inbox.Viewer{}, "nobody"); err != nil || got == nil || len(got) != 0 {
		t.Errorf("an unknown source = %#v, %v, want an empty list", got, err)
	}
}

// A mark goes to the source its id names, with the source's own ids; what waits has no read state and
// is not marked; an id that names nothing is ignored; the change is announced once.
func TestBox_RoutesMarksToTheirSource(t *testing.T) {
	log := &fakeMarked{fakeSource: fakeSource{items: []inbox.Item{{ID: "a"}, {ID: "b"}}}}
	runs := &fakeMarked{fakeSource: fakeSource{items: []inbox.Item{{ID: "a"}}}}
	b := inbox.NewBox()
	b.Add("log", log)
	b.Add("runs", runs)
	b.Add("asks", &fakeSource{items: []inbox.Item{{ID: "w", Waiting: true}}})
	var announced atomic.Int32
	b.OnChange(func() { announced.Add(1) })

	if err := b.MarkRead("log:a", "asks:w", "ghost:x", "no-prefix", "log:nothing"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(log.marked[0], []string{"a", "nothing"}) || len(runs.marked) != 0 {
		t.Errorf("log got %v, runs %v: a mark must reach only the source it names", log.marked, runs.marked)
	}
	if announced.Load() != 1 {
		t.Errorf("announced %d times, want once", announced.Load())
	}
	if err := b.MarkRead("log:a"); err != nil || announced.Load() != 1 {
		t.Errorf("marking what is read again announced (%d, %v)", announced.Load(), err)
	}

	if err := b.MarkAllRead(); err != nil {
		t.Fatal(err)
	}
	if len(log.marked[len(log.marked)-1]) != 0 || len(runs.marked) != 1 || len(runs.marked[0]) != 0 {
		t.Errorf("mark all: log %v, runs %v, want every source asked for all of its items", log.marked, runs.marked)
	}
	got, _ := b.Items(inbox.Viewer{})
	if n := inbox.Unread(got); n != 1 {
		t.Errorf("unread after marking all = %d, want the waiting one alone", n)
	}
}

// A source that cannot list fails the list rather than leaving a hole nobody notices.
func TestBox_ASourceThatFailsFailsTheList(t *testing.T) {
	b := inbox.NewBox()
	b.Add("runs", &fakeSource{err: errors.New("disk")})
	if _, err := b.Items(inbox.Viewer{}); err == nil {
		t.Error("a failing source went unnoticed")
	}
}

// Registering is wiring: a name that cannot prefix an id, or one taken, is a programming error.
func TestBox_AddRefusesBadNames(t *testing.T) {
	for _, name := range []string{"", "a:b", "taken"} {
		b := inbox.NewBox()
		b.Add("taken", &fakeSource{})
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("Add(%q) did not panic", name)
				}
			}()
			b.Add(name, &fakeSource{})
		}()
	}
}
