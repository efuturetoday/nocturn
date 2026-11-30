package widget_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/internal/widget"
)

// layoutRig is an engine that never runs (nothing here needs a refresh) and records its events.
type layoutRig struct {
	e    *widget.Engine
	mu   sync.Mutex
	evs  []widget.Event
	path string
}

func newLayoutRig(t *testing.T, path string) *layoutRig {
	t.Helper()
	r := &layoutRig{path: path}
	e, err := widget.New(widget.Config{ReadOnly: everyTool, Path: path, Kinds: widget.Builtin(), Caller: &caller{answer: fuelAnswer},
		Env:      func() widget.Env { return widget.Env{Places: []string{"home", "work"}, Loc: time.UTC} },
		OnChange: func(ev widget.Event) { r.mu.Lock(); r.evs = append(r.evs, ev); r.mu.Unlock() }})
	if err != nil {
		t.Fatal(err)
	}
	r.e = e
	return r
}

// laidOut counts the Layout events so far.
func (r *layoutRig) laidOut() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, ev := range r.evs {
		if ev.Layout {
			n++
		}
	}
	return n
}

// named is fuelWidget under another name, with view as its view.
func named(name string, view widget.Variant) widget.Widget {
	w := fuelWidget()
	w.Name, w.View = name, view
	return w
}

var (
	statView = widget.Of("stat", map[string]any{"value": "price"})
	listView = widget.Of("list", map[string]any{"items": "rows", "title": "name"})
)

func pins(ps ...string) []widget.Pin {
	var out []widget.Pin
	for i := 0; i+1 < len(ps); i += 2 {
		out = append(out, widget.Pin{Widget: ps[i], Size: widget.Size(ps[i+1])})
	}
	return out
}

func TestSizes_EveryViewDeclaresThem(t *testing.T) {
	k := widget.Builtin()
	for _, v := range k.Views.Kinds() {
		s, ok := k.SizesOf(v)
		if !ok || !s.Allows(s.Default) {
			t.Errorf("view %q declares sizes %+v", v, s)
		}
	}
	if s, _ := k.SizesOf("list"); s.Allows(widget.SizeSmall) || s.Default != widget.SizeWide {
		t.Errorf("a list may be %+v", s)
	}
	if got, err := k.SizeFor("stat", ""); err != nil || got != widget.SizeSmall {
		t.Errorf("a stat's default = %q %v", got, err)
	}
	if _, err := k.SizeFor("stat", widget.SizeTall); err == nil {
		t.Error("a tall stat was allowed")
	}
	if _, err := k.SizeFor("map", widget.SizeWide); err == nil {
		t.Error("an unknown view had sizes")
	}
}

// A widget made stands at the end of Home at its view's default size, or at the size it was made
// with; one replaced keeps its place, and its size while its view allows it; one deleted leaves.
func TestHome_FollowsTheWidgets(t *testing.T) {
	r := newLayoutRig(t, filepath.Join(t.TempDir(), widget.StoreFile))
	for _, w := range []widget.Widget{named("a", statView), named("b", listView)} {
		if _, err := r.e.PutWidget(w, "owner", false); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.e.PutWidgetAt(named("c", listView), "assistant", false, widget.SizeTall); err != nil {
		t.Fatal(err)
	}
	if _, err := r.e.PutWidgetAt(named("d", statView), "assistant", false, widget.SizeTall); err == nil {
		t.Fatal("a tall stat was made")
	}
	if _, ok := r.e.Get("d"); ok {
		t.Fatal("a widget refused for its size was kept")
	}
	if got := r.e.Home(); !slices.Equal(got, pins("a", "small", "b", "wide", "c", "tall")) {
		t.Fatalf("home = %v", got)
	}
	if r.laidOut() != 3 {
		t.Fatalf("%d layout events for three widgets made", r.laidOut())
	}

	// a becomes a list: small is no list's size, so it takes a list's default where it stands.
	if _, err := r.e.PutWidget(named("a", listView), "owner", true); err != nil {
		t.Fatal(err)
	}
	// c is replaced as it is: it keeps its place and its size, and Home does not change.
	before := r.laidOut()
	if _, err := r.e.PutWidget(named("c", listView), "owner", true); err != nil {
		t.Fatal(err)
	}
	if r.laidOut() != before {
		t.Fatal("replacing a widget as it stood told of a new layout")
	}
	if _, err := r.e.Delete("b"); err != nil {
		t.Fatal(err)
	}
	if got := r.e.Home(); !slices.Equal(got, pins("a", "wide", "c", "tall")) {
		t.Fatalf("home = %v", got)
	}
}

// Arranging takes known widgets at sizes their views allow, each once; a refused arrangement changes
// nothing, a widget left out follows, and the order is stored for the next start.
func TestHome_Arrange(t *testing.T) {
	path := filepath.Join(t.TempDir(), widget.StoreFile)
	r := newLayoutRig(t, path)
	for _, w := range []widget.Widget{named("a", statView), named("b", statView), named("c", listView)} {
		if _, err := r.e.PutWidget(w, "owner", false); err != nil {
			t.Fatal(err)
		}
	}
	watch := parcelWatch()
	if _, err := r.e.PutWatch(watch, "owner", false); err != nil {
		t.Fatal(err)
	}
	if got := r.e.Home(); !slices.Equal(got, pins("a", "small", "b", "small", "c", "wide")) {
		t.Fatalf("a watch stands on Home, or the order is not the making's: %v", got)
	}
	was := r.e.Home()
	events := r.laidOut()
	for _, tc := range []struct {
		name string
		pins []widget.Pin
	}{
		{"an unknown widget", pins("c", "wide", "zzz", "small")},
		{"a watch", pins("parcel", "wide")},
		{"a size its view refuses", pins("c", "small", "a", "small")},
		{"no size", pins("a", "")},
		{"a size that is none", pins("a", "huge")},
		{"a widget twice", pins("a", "small", "a", "wide")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := r.e.Arrange(tc.pins); !errors.Is(err, widget.ErrLayout) {
				t.Fatalf("Arrange(%v) = %v, want ErrLayout", tc.pins, err)
			}
			if got := r.e.Home(); !slices.Equal(got, was) || r.laidOut() != events {
				t.Fatalf("a refused arrangement changed Home: %v", got)
			}
		})
	}

	if err := r.e.Arrange(pins("c", "tall", "b", "wide")); err != nil {
		t.Fatal(err)
	}
	want := pins("c", "tall", "b", "wide", "a", "small")
	if got := r.e.Home(); !slices.Equal(got, want) {
		t.Fatalf("home = %v, want %v", got, want)
	}
	if r.laidOut() != events+1 {
		t.Fatalf("an arrangement told %d times", r.laidOut()-events)
	}
	if err := r.e.Arrange(want); err != nil || r.laidOut() != events+1 {
		t.Fatalf("an arrangement that changes nothing: %v, told %d times", err, r.laidOut()-events)
	}
	if err := r.e.Arrange(pins("a", "wide")); err != nil {
		t.Fatal(err)
	}

	r.e.Close()
	again := newLayoutRig(t, path)
	if got := again.e.Home(); !slices.Equal(got, pins("a", "wide", "c", "tall", "b", "wide")) {
		t.Fatalf("after a restart home = %v", got)
	}
}

// A store written before Home was arranged has none: its widgets stand in the order they were made,
// each at its view's default size.
func TestHome_StoreWithoutOne(t *testing.T) {
	path := filepath.Join(t.TempDir(), widget.StoreFile)
	recs := []widget.Record{}
	for i, w := range []widget.Widget{named("zeta", listView), named("alpha", statView)} {
		recs = append(recs, widget.Record{Widget: &w, State: widget.State{Status: widget.StatusPending, Created: time.Date(2026, 1, 1+i, 0, 0, 0, 0, time.UTC)}})
	}
	data, err := json.Marshal(map[string]any{"version": 1, "records": recs})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	r := newLayoutRig(t, path)
	if got := r.e.Home(); !slices.Equal(got, pins("zeta", "wide", "alpha", "small")) {
		t.Fatalf("home = %v", got)
	}
}
