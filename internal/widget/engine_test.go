package widget_test

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/widget"
)

// everyTool says every tool only reads: these tests are about other things.
func everyTool(string) bool { return true }

// call is one call the fake caller saw.
type call struct {
	holder   permtree.Holder
	tool     string
	args     string
	attended bool
}

// caller answers from a function and records every call.
type caller struct {
	mu     sync.Mutex
	calls  []call
	answer func(c call) (string, error)
}

func (f *caller) Call(_ context.Context, h permtree.Holder, tool, args string, attended bool) (string, error) {
	c := call{h, tool, args, attended}
	f.mu.Lock()
	f.calls = append(f.calls, c)
	f.mu.Unlock()
	return f.answer(c)
}

func (f *caller) seen() []call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

type rig struct {
	e      *widget.Engine
	caller *caller
	mu     sync.Mutex
	events []widget.Event
	told   []string
	items  *fakeItems
	stop   func()
}

func (r *rig) evs() []widget.Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.events)
}

func newRig(t *testing.T, path string, answer func(call) (string, error), limits widget.Limits) *rig {
	t.Helper()
	r := &rig{caller: &caller{answer: answer}, items: &fakeItems{gone: map[string]bool{}}}
	e, err := widget.New(widget.Config{ReadOnly: everyTool,
		Path: path, Kinds: widget.Builtin(), Caller: r.caller, Items: r.items, Limits: limits,
		Env: func() widget.Env { return widget.Env{Places: []string{"home", "work"}, Loc: time.UTC} },
		Notify: func(_ context.Context, title, msg string) error {
			r.mu.Lock()
			r.told = append(r.told, title+": "+msg)
			r.mu.Unlock()
			return nil
		},
		OnChange: func(ev widget.Event) { r.mu.Lock(); r.events = append(r.events, ev); r.mu.Unlock() },
	})
	if err != nil {
		t.Fatal(err)
	}
	r.e = e
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.Run(ctx); close(done) }()
	r.stop = func() { cancel(); <-done }
	return r
}

func fuelAnswer(c call) (string, error) {
	var args map[string]string
	_ = json.Unmarshal([]byte(c.args), &args)
	price := 1.659
	if args["fuel"] == "diesel" {
		price = 1.549
	}
	return fmt.Sprintf(`{"stations":[{"name":"Aral %s","price":%v},{"name":"Jet","price":1.7}]}`, args["place"], price), nil
}

func accept(t *testing.T, e *widget.Engine, name string) widget.Request {
	t.Helper()
	req, err := e.Request(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Accept(name, req.Hash); err != nil {
		t.Fatal(err)
	}
	return req
}

func TestEngine_WidgetRunsOnlyOnceAcceptedAndWhileLookedAt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t, filepath.Join(t.TempDir(), widget.StoreFile), fuelAnswer, widget.Limits{Idle: time.Hour})
		defer r.stop()
		if _, err := r.e.PutWidget(fuelWidget(), "assistant", false); err != nil {
			t.Fatal(err)
		}
		r.e.Seen()
		synctest.Wait()
		if n := len(r.caller.seen()); n != 0 {
			t.Fatalf("a pending widget made %d calls", n)
		}
		if rec, _ := r.e.Get("fuel"); rec.State.Status != widget.StatusPending {
			t.Fatalf("status = %s, want pending", rec.State.Status)
		}

		// The request is every call the widget can make: the source over both fuels and both places,
		// and the action key over both places, attended.
		req := accept(t, r.e, "fuel")
		var refresh, keys int
		for _, c := range req.Calls {
			if c.Attended {
				keys++
			} else {
				refresh++
			}
		}
		if refresh != 4 || keys != 2 || req.Holder != permtree.Widget("fuel") {
			t.Fatalf("request = %+v", req)
		}
		synctest.Wait()
		calls := r.caller.seen()
		if len(calls) != 1 || calls[0].holder != permtree.Widget("fuel") || calls[0].attended ||
			calls[0].args != `{"fuel":"e5","place":"home"}` {
			t.Fatalf("calls = %+v", calls)
		}
		rec, _ := r.e.Get("fuel")
		if rec.State.Status != widget.StatusOK || !strings.Contains(string(rec.State.Model), `"value":1.659`) {
			t.Fatalf("after the run: %+v %s", rec.State, rec.State.Model)
		}

		time.Sleep(15 * time.Minute)
		synctest.Wait()
		if n := len(r.caller.seen()); n != 2 {
			t.Fatalf("after 15 minutes: %d calls, want 2", n)
		}

		// Nobody looks for over an hour: the widget pauses, and a look brings it back.
		time.Sleep(2 * time.Hour)
		synctest.Wait()
		before := len(r.caller.seen())
		if rec, _ := r.e.Get("fuel"); rec.State.Status != widget.StatusPaused {
			t.Fatalf("status = %s, want paused", rec.State.Status)
		}
		time.Sleep(time.Hour)
		synctest.Wait()
		if n := len(r.caller.seen()); n != before {
			t.Fatalf("a paused widget ran: %d calls, was %d", n, before)
		}
		r.e.Seen()
		synctest.Wait()
		if n := len(r.caller.seen()); n != before+1 {
			t.Fatalf("a look did not run it: %d calls, was %d", n, before)
		}
	})
}

func TestEngine_ControlsSetParametersDrillAndAct(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t, filepath.Join(t.TempDir(), widget.StoreFile), fuelAnswer, widget.Limits{Idle: -1})
		defer r.stop()
		if _, err := r.e.PutWidget(fuelWidget(), "owner", false); err != nil {
			t.Fatal(err)
		}
		if _, err := r.e.Use(context.Background(), "fuel", 0, json.RawMessage(`{"value":"diesel"}`)); err == nil {
			t.Fatal("a control of a pending widget was used")
		}
		accept(t, r.e, "fuel")
		synctest.Wait()

		if _, err := r.e.Use(context.Background(), "fuel", 0, json.RawMessage(`{"value":"lpg"}`)); err == nil {
			t.Fatal("a value the segment does not offer was set")
		}
		if _, err := r.e.Use(context.Background(), "fuel", 1, json.RawMessage(`{"value":"work"}`)); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		calls := r.caller.seen()
		if last := calls[len(calls)-1]; last.args != `{"fuel":"e5","place":"work"}` {
			t.Fatalf("after picking work: %+v", last)
		}
		models := r.e.Controls("fuel")
		if len(models) != 4 || models[1].Kind != "picker" || !strings.Contains(fmt.Sprint(models[1].Model), "work") {
			t.Fatalf("controls = %+v", models)
		}

		detail, err := r.e.Use(context.Background(), "fuel", 2, nil)
		if err != nil {
			t.Fatal(err)
		}
		if d, _ := json.Marshal(detail); !strings.Contains(string(d), `"kind":"list"`) || !strings.Contains(string(d), "Aral work") {
			t.Fatalf("drill = %s", d)
		}

		if _, err := r.e.Use(context.Background(), "fuel", 3, nil); err != nil {
			t.Fatal(err)
		}
		calls = r.caller.seen()
		if last := calls[len(calls)-1]; last.tool != "fuel_refresh" || !last.attended || last.args != `{"place":"work"}` {
			t.Fatalf("action key call = %+v", last)
		}
	})
}

func TestEngine_BackoffAndDenial(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		fail := fmt.Errorf("upstream down")
		answer := func(call) (string, error) {
			mu.Lock()
			defer mu.Unlock()
			return "", fail
		}
		r := newRig(t, filepath.Join(t.TempDir(), widget.StoreFile), answer, widget.Limits{Idle: -1})
		defer r.stop()
		w := fuelWidget()
		w.Refresh = widget.Of("interval", map[string]any{"every": "1m"})
		if _, err := r.e.PutWidget(w, "owner", false); err != nil {
			t.Fatal(err)
		}
		accept(t, r.e, "fuel")
		synctest.Wait()
		// Failures at 0, then 1m, 2m, 4m, 8m after each: five runs in the first 15 minutes, not 16.
		time.Sleep(15*time.Minute + time.Second)
		synctest.Wait()
		if n := len(r.caller.seen()); n != 5 {
			t.Fatalf("%d calls in 15 minutes of failures, want 5", n)
		}
		rec, _ := r.e.Get("fuel")
		if rec.State.Status != widget.StatusError || rec.State.Failures != 5 {
			t.Fatalf("state = %+v", rec.State)
		}

		mu.Lock()
		fail = fmt.Errorf("http_read: %w", gate.ErrDenied)
		mu.Unlock()
		time.Sleep(16 * time.Minute)
		synctest.Wait()
		if rec, _ := r.e.Get("fuel"); rec.State.Status != widget.StatusDenied {
			t.Fatalf("status = %s, want denied", rec.State.Status)
		}
	})
}

func TestEngine_QuotaHolds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t, filepath.Join(t.TempDir(), widget.StoreFile), fuelAnswer, widget.Limits{Idle: -1, CallsPerHour: 3})
		defer r.stop()
		w := fuelWidget()
		w.Refresh = widget.Of("interval", map[string]any{"every": "1m"})
		if _, err := r.e.PutWidget(w, "owner", false); err != nil {
			t.Fatal(err)
		}
		accept(t, r.e, "fuel")
		time.Sleep(30 * time.Minute)
		synctest.Wait()
		if n := len(r.caller.seen()); n != 3 {
			t.Fatalf("%d calls within the hour, want the quota of 3", n)
		}
	})
}

func parcelWatch() widget.Watch {
	return widget.Watch{
		Spec: widget.Spec{
			Name: "parcel", Title: "Parcel",
			Source:  widget.Source{Tool: "parcel_status", Args: json.RawMessage(`{"number":"123"}`)},
			Refresh: widget.Of("interval", map[string]any{"every": "30m"}),
			Map:     widget.Mapping{"status": {Expr: "$.status"}},
			Item:    "item-7",
		},
		When: widget.Of("changed", map[string]any{"value": "status"}),
		Then: []widget.Variant{
			widget.Of("notify", map[string]any{"message": "now {status}"}),
			widget.Of("append_history", map[string]any{"line": "{status}"}),
		},
	}
}

func TestEngine_WatchActsOnChangeAndEndsWithItsItem(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		state := "in transit"
		answer := func(call) (string, error) {
			mu.Lock()
			defer mu.Unlock()
			return `{"status":"` + state + `"}`, nil
		}
		r := newRig(t, filepath.Join(t.TempDir(), widget.StoreFile), answer, widget.Limits{Idle: time.Minute})
		defer r.stop()
		if _, err := r.e.PutWatch(parcelWatch(), "assistant", false); err != nil {
			t.Fatal(err)
		}
		req := accept(t, r.e, "parcel")
		if req.Holder != permtree.Watch("parcel") || len(req.Calls) != 1 {
			t.Fatalf("request = %+v", req)
		}
		synctest.Wait()
		// Watches never pause, though nobody looks.
		time.Sleep(30 * time.Minute)
		synctest.Wait()
		r.mu.Lock()
		told := len(r.told)
		r.mu.Unlock()
		if n := len(r.caller.seen()); n != 2 || told != 0 {
			t.Fatalf("%d calls and %d notices while nothing changed", n, told)
		}
		mu.Lock()
		state = "out for delivery"
		mu.Unlock()
		time.Sleep(30 * time.Minute)
		synctest.Wait()
		r.mu.Lock()
		got := slices.Clone(r.told)
		r.mu.Unlock()
		if len(got) != 1 || got[0] != "Parcel: now out for delivery" || len(r.items.history()) != 1 {
			t.Fatalf("told %q, history %q", got, r.items.history())
		}

		r.items.end("item-7")
		time.Sleep(30 * time.Minute)
		synctest.Wait()
		if _, ok := r.e.Get("parcel"); ok {
			t.Fatal("the watch outlived its item")
		}
		evs := r.evs()
		if last := evs[len(evs)-1]; !last.Removed || last.Kind != widget.KindWatch {
			t.Fatalf("last event = %+v", last)
		}
	})
}

func TestEngine_StoreSurvivesARestartAndAnUpdateResets(t *testing.T) {
	path := filepath.Join(t.TempDir(), widget.StoreFile)
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t, path, fuelAnswer, widget.Limits{Idle: -1})
		if _, err := r.e.PutWidget(fuelWidget(), "owner", false); err != nil {
			t.Fatal(err)
		}
		if _, err := r.e.PutWidget(fuelWidget(), "owner", false); err == nil {
			t.Fatal("a second widget of one name was made")
		}
		if _, err := r.e.PutWatch(widget.Watch{Spec: fuelWidget().Spec}, "owner", true); err == nil {
			t.Fatal("a widget was replaced by a watch")
		}
		accept(t, r.e, "fuel")
		synctest.Wait()
		r.stop()
	})
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t, path, fuelAnswer, widget.Limits{Idle: -1})
		defer r.stop()
		rec, ok := r.e.Get("fuel")
		if !ok || rec.State.Status != widget.StatusOK || rec.State.Values["price"] != 1.659 {
			t.Fatalf("after a restart: %+v", rec.State)
		}
		w := fuelWidget()
		w.Title = "Fuel, cheaper"
		if _, err := r.e.PutWidget(w, "assistant", true); err != nil {
			t.Fatal(err)
		}
		if rec, _ := r.e.Get("fuel"); rec.State.Status != widget.StatusPending || rec.State.By != "owner" {
			t.Fatalf("an update kept what was accepted: %+v", rec.State)
		}
		evs := r.evs()
		if last := evs[len(evs)-1]; !last.Reset {
			t.Fatalf("the update did not say it reset: %+v", last)
		}
		if _, err := r.e.Delete("fuel"); err != nil {
			t.Fatal(err)
		}
		if _, ok := r.e.Get("fuel"); ok {
			t.Fatal("deleted, still there")
		}
	})
}

// A new place is a new target: the request as it is now differs from what was accepted, and the
// widget waits again.
func TestEngine_ANewPlaceWaitsForTheOwner(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		places := []string{"home"}
		var mu sync.Mutex
		c := &caller{answer: fuelAnswer}
		e, err := widget.New(widget.Config{ReadOnly: everyTool, Path: filepath.Join(t.TempDir(), widget.StoreFile), Kinds: widget.Builtin(), Caller: c,
			Limits: widget.Limits{Idle: -1},
			Env: func() widget.Env {
				mu.Lock()
				defer mu.Unlock()
				return widget.Env{Places: slices.Clone(places), Loc: time.UTC}
			}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.PutWidget(fuelWidget(), "owner", false); err != nil {
			t.Fatal(err)
		}
		accept(t, e, "fuel")
		mu.Lock()
		places = append(places, "gym")
		mu.Unlock()
		if rec, _ := e.Get("fuel"); rec.State.Status != widget.StatusPending {
			t.Fatalf("status = %s, want pending after a new place", rec.State.Status)
		}
	})
}

// A parameter a control sets holds one of the values it offers: the request enumerates the
// control's values in its place, so a value beside them would be a refresh call nobody accepted.
func TestEngine_AParameterIsFixedOrOffered(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		places := []string{"home", "work"}
		var mu sync.Mutex
		c := &caller{answer: fuelAnswer}
		e, err := widget.New(widget.Config{ReadOnly: everyTool, Path: filepath.Join(t.TempDir(), widget.StoreFile), Kinds: widget.Builtin(), Caller: c,
			Limits: widget.Limits{Idle: -1},
			Env: func() widget.Env {
				mu.Lock()
				defer mu.Unlock()
				return widget.Env{Places: slices.Clone(places), Loc: time.UTC}
			}})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { e.Run(ctx); close(done) }()
		defer func() { cancel(); <-done }()

		w := fuelWidget()
		w.Params["place"] = "office"
		if _, err := e.PutWidget(w, "assistant", false); err == nil || !strings.Contains(err.Error(), "office") {
			t.Fatalf("a value the picker does not offer was taken: %v", err)
		}
		w = fuelWidget()
		w.Params["place"] = "work"
		if _, err := e.PutWidget(w, "assistant", false); err != nil {
			t.Fatal(err)
		}

		// The household drops the place the widget is set to: what the owner accepts now names home
		// alone, and the refresh does not call work.
		mu.Lock()
		places = []string{"home"}
		mu.Unlock()
		req := accept(t, e, "fuel")
		synctest.Wait()
		for _, call := range c.seen() {
			if !slices.ContainsFunc(req.Calls, func(rc widget.Call) bool { return rc.Tool == call.tool && rc.Args == call.args }) {
				t.Fatalf("the refresh called %s %s, which the accepted request %+v does not name", call.tool, call.args, req.Calls)
			}
		}
		if rec, _ := e.Get("fuel"); rec.State.Status != widget.StatusError || !strings.Contains(rec.State.Error, `"work"`) {
			t.Fatalf("state = %+v", rec.State)
		}
	})
}

// A widget deleted and made again by the same name while a run of the old one is inside its call
// keeps the new description: the old run's result is dropped, not stored over it.
func TestEngine_AnOldRunDoesNotOverwriteANewWidget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		entered := make(chan struct{}, 1)
		release := make(chan struct{})
		answer := func(c call) (string, error) {
			select {
			case entered <- struct{}{}:
			default:
			}
			<-release
			return fuelAnswer(c)
		}
		r := newRig(t, filepath.Join(t.TempDir(), widget.StoreFile), answer, widget.Limits{Idle: -1})
		defer r.stop()
		if _, err := r.e.PutWidget(fuelWidget(), "owner", false); err != nil {
			t.Fatal(err)
		}
		accept(t, r.e, "fuel")
		<-entered

		if _, err := r.e.Delete("fuel"); err != nil {
			t.Fatal(err)
		}
		again := fuelWidget()
		again.Title = "Fuel, made again"
		if _, err := r.e.PutWidget(again, "assistant", false); err != nil {
			t.Fatal(err)
		}
		close(release)
		synctest.Wait()

		rec, ok := r.e.Get("fuel")
		if !ok || rec.Widget.Title != "Fuel, made again" || rec.State.Status != widget.StatusPending || rec.State.Values != nil {
			t.Fatalf("after the old run ended: %+v %+v", rec.Widget, rec.State)
		}
	})
}

// What the owner accepts of a watch is its calls and what it does on its own: a description whose
// actions, condition or mapping changed is a request they have not seen, and a stale acceptance of
// the old one does not count for it. The same description hashes alike after a restart.
func TestEngine_AWatchsActionsArePartOfItsRequest(t *testing.T) {
	path := filepath.Join(t.TempDir(), widget.StoreFile)
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t, path, func(call) (string, error) { return `{"status":"in transit"}`, nil }, widget.Limits{Idle: -1})
		defer r.stop()
		if _, err := r.e.PutWatch(parcelWatch(), "assistant", false); err != nil {
			t.Fatal(err)
		}
		shown, err := r.e.Request("parcel")
		if err != nil {
			t.Fatal(err)
		}
		for name, edit := range map[string]func(*widget.Watch){
			"an action": func(w *widget.Watch) {
				w.Then = append(w.Then, widget.Of("create_item", map[string]any{"type": "task", "title": "Parcel {status}"}))
			},
			"a notice's text": func(w *widget.Watch) { w.Then[0] = widget.Of("notify", map[string]any{"message": "gone: {status}"}) },
			"the condition": func(w *widget.Watch) {
				w.When = widget.Of("predicate", map[string]any{"all": []map[string]any{{"value": "status", "op": "eq", "to": "x"}}})
			},
			"the mapping": func(w *widget.Watch) { w.Map = widget.Mapping{"status": {Expr: "$.code"}} },
		} {
			w := parcelWatch()
			edit(&w)
			if _, err := r.e.PutWatch(w, "assistant", true); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if err := r.e.Accept("parcel", shown.Hash); err == nil {
				t.Errorf("%s changed, and the acceptance of the old request counted", name)
			}
		}
		if _, err := r.e.PutWatch(parcelWatch(), "assistant", true); err != nil {
			t.Fatal(err)
		}
		accept(t, r.e, "parcel")
		r.stop()
		again := newRig(t, path, func(call) (string, error) { return `{"status":"in transit"}`, nil }, widget.Limits{Idle: -1})
		defer again.stop()
		if rec, _ := again.e.Get("parcel"); rec.State.Status == widget.StatusPending {
			t.Fatalf("the same watch waits again after a restart: %+v", rec.State)
		}
	})
}

// What the calls reach beyond themselves, as the workspace reads it (a plugin's hosts), is part of
// the request: a reach that grows makes the widget wait for the owner again.
func TestEngine_AChangedReachWaitsForTheOwner(t *testing.T) {
	var mu sync.Mutex
	hosts := "api.example.com"
	e, err := widget.New(widget.Config{ReadOnly: everyTool, Path: filepath.Join(t.TempDir(), widget.StoreFile), Kinds: widget.Builtin(),
		Caller: &caller{answer: fuelAnswer}, Limits: widget.Limits{Idle: -1},
		Env: func() widget.Env { return widget.Env{Places: []string{"home", "work"}, Loc: time.UTC} },
		Reach: func(calls []widget.Call) []byte {
			mu.Lock()
			defer mu.Unlock()
			return fmt.Append(nil, len(calls), hosts)
		}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.PutWidget(fuelWidget(), "owner", false); err != nil {
		t.Fatal(err)
	}
	shown := accept(t, e, "fuel")
	if rec, _ := e.Get("fuel"); rec.State.Status == widget.StatusPending {
		t.Fatalf("accepted, still pending: %+v", rec.State)
	}
	mu.Lock()
	hosts = "api.example.com,tracker.example.net"
	mu.Unlock()
	if rec, _ := e.Get("fuel"); rec.State.Status != widget.StatusPending {
		t.Fatalf("a grown reach kept the acceptance: %+v", rec.State)
	}
	if err := e.Accept("fuel", shown.Hash); err == nil {
		t.Fatal("the acceptance of the old reach counted")
	}
}
