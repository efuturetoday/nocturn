package widget_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/widget"
)

// fuelTemplate is a plugin "fuel"'s template: its source the read-only tool prices over a fuel (a
// segment) and a place (a picker over the household's places), an action key on refresh.
func fuelTemplate() widget.Template {
	return widget.Template{
		ID: "cheapest", Title: "Cheapest fuel",
		Params: json.RawMessage(`{"type":"object","properties":{` +
			`"place":{"type":"string","default":"home","maxLength":40},` +
			`"fuel":{"type":"string","enum":["e5","diesel"],"default":"e5"}}}`),
		Source:  widget.Source{Tool: "prices", Args: json.RawMessage(`{"place":"{{param.place}}","fuel":"{{param.fuel}}"}`)},
		Refresh: widget.Of("interval", map[string]any{"every": "15m"}),
		Map:     widget.Mapping{"price": {Expr: "$.stations[0].price"}},
		View:    widget.Of("stat", map[string]any{"value": "price"}),
		Controls: []widget.Variant{
			widget.Of("segment", map[string]any{"param": "fuel", "options": []map[string]string{
				{"label": "E5", "value": "e5"}, {"label": "Diesel", "value": "diesel"}}}),
			widget.Of("picker", map[string]any{"param": "place", "places": true}),
			widget.Of("action", map[string]any{"label": "Refresh", "source": map[string]any{"tool": "refresh", "args": map[string]string{"place": "{{param.place}}"}}}),
		},
	}
}

// placeTarget reads a call's target at /place, as a plugin tool mapped on its place does.
func placeTarget(args string) ([]string, error) {
	var a struct {
		Place string `json:"place"`
	}
	if err := json.Unmarshal([]byte(args), &a); err != nil {
		return nil, err
	}
	return []string{a.Place}, nil
}

// fuelTools are the plugin's tools: prices only reads and is mapped on its place; refresh is an
// action key's and may change things.
func fuelTools() []widget.PluginTool {
	return []widget.PluginTool{{Name: "prices", ReadOnly: true, Targets: placeTarget}, {Name: "refresh", Targets: placeTarget}}
}

func fuelDefinition(t *testing.T, tpl widget.Template) widget.Definition {
	t.Helper()
	d, err := tpl.Definition(widget.Builtin(), "fuel", fuelTools(), []string{"creativecommons.tankerkoenig.de"})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestTemplate_ASourceMustOnlyRead(t *testing.T) {
	writing := []widget.PluginTool{{Name: "prices", Targets: placeTarget}, {Name: "refresh", Targets: placeTarget}}
	err := fuelTemplate().Validate(widget.Builtin(), "fuel", writing)
	if err == nil || !strings.Contains(err.Error(), "read-only") || !strings.Contains(err.Error(), `"prices"`) {
		t.Fatalf("a template whose source may change things: %v", err)
	}
	// The action key calls refresh, which is not read-only: a key is a person's press, not a refresh.
	if err := fuelTemplate().Validate(widget.Builtin(), "fuel", fuelTools()); err != nil {
		t.Fatalf("a read-only source with a writing key: %v", err)
	}
}

func TestTemplate_AFreeParameterReachesNoTarget(t *testing.T) {
	free := fuelTemplate()
	free.Controls = free.Controls[:1] // no picker: the place is whatever the form takes
	if err := free.Validate(widget.Builtin(), "fuel", fuelTools()); err == nil || !strings.Contains(err.Error(), `"place"`) {
		t.Fatalf("a free parameter reaching the tool's target: %v", err)
	}
	// A free parameter that reaches no target is the point of one (a tracking number).
	note := fuelTemplate()
	note.Params = json.RawMessage(`{"type":"object","properties":{"place":{"type":"string","default":"home"},` +
		`"fuel":{"type":"string","enum":["e5","diesel"],"default":"e5"},"note":{"type":"string","default":"x","maxLength":20}}}`)
	note.Source.Args = json.RawMessage(`{"place":"{{param.place}}","fuel":"{{param.fuel}}","note":"{{param.note}}"}`)
	d, err := note.Definition(widget.Builtin(), "fuel", fuelTools(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := d.Params(); got["note"] != "any" || got["place"] != "the household's places" || got["fuel"] != "diesel, e5" {
		t.Errorf("params = %v", got)
	}
}

func TestDefinition_DeclaresItsCallsOnce(t *testing.T) {
	d := fuelDefinition(t, fuelTemplate())
	if d.Holder != permtree.Widget("fuel/cheapest") || d.Holder.Validate() != nil {
		t.Fatalf("holder %q", d.Holder)
	}
	// Two fuels at "the household's places", and the key at the same: what the review shows.
	want := []widget.Call{
		{Tool: "fuel_prices", Args: `{"fuel":"diesel","place":"{{places}}"}`},
		{Tool: "fuel_prices", Args: `{"fuel":"e5","place":"{{places}}"}`},
		{Tool: "fuel_refresh", Args: `{"place":"{{places}}"}`, Attended: true},
	}
	if len(d.Calls) != len(want) {
		t.Fatalf("calls = %+v", d.Calls)
	}
	for i := range want {
		if d.Calls[i] != want[i] {
			t.Errorf("call %d = %+v, want %+v", i, d.Calls[i], want[i])
		}
	}
	if d.Every != 15*time.Minute || d.Runs != widget.RunsBackground || len(d.Places) != 1 || d.Places[0] != widget.PlacePinned {
		t.Errorf("declares %v %s %v", d.Every, d.Runs, d.Places)
	}
	// The household's places are a value it declares, not today's list: a new place keeps its hash,
	// and the column is written for the places there are.
	req, err := d.Request(widget.Env{Places: []string{"home", "work"}})
	if err != nil || len(req.Calls) != 6 || req.Hash != d.Hash || req.Holder != d.Holder {
		t.Fatalf("request = %+v, %v", req, err)
	}
	// Whatever the owner decides on is in the hash: the calls, the interval, when and where it runs,
	// and what the plugin's code reaches.
	changes := map[string]func(*widget.Template){
		"interval": func(t *widget.Template) { t.Refresh = widget.Of("interval", map[string]any{"every": "5m"}) },
		"runs":     func(t *widget.Template) { t.Runs = widget.RunsWatched },
		"places":   func(t *widget.Template) { t.Places = []widget.Place{widget.PlacePinned, widget.PlaceChat} },
		"a value": func(t *widget.Template) {
			t.Controls[0] = widget.Of("segment", map[string]any{"param": "fuel", "options": []map[string]string{
				{"label": "E5", "value": "e5"}, {"label": "E10", "value": "e10"}}})
		},
	}
	for what, change := range changes {
		tpl := fuelTemplate()
		change(&tpl)
		if fuelDefinition(t, tpl).Hash == d.Hash {
			t.Errorf("another %s kept the hash", what)
		}
	}
	other, err := fuelTemplate().Definition(widget.Builtin(), "fuel", fuelTools(), []string{"evil.example"})
	if err != nil || other.Hash == d.Hash {
		t.Errorf("another reach kept the hash: %v", err)
	}
	// A view or a title is not a call: a new version that changes only them keeps the acceptance.
	cosmetic := fuelTemplate()
	cosmetic.Title, cosmetic.View = "Fuel", widget.Of("stat", map[string]any{"value": "price", "unit": "€"})
	if fuelDefinition(t, cosmetic).Hash != d.Hash {
		t.Error("a new title and view changed the hash")
	}
}

// defRig is an engine whose plugin offers the fuel template's definition, which a test may change
// (a plugin update), and whose tools all only read but those in writes.
type defRig struct {
	e      *widget.Engine
	caller *caller
	mu     sync.Mutex
	def    widget.Definition
	writes map[string]bool
	stop   func()
}

func newDefRig(t *testing.T, path string, limits widget.Limits) *defRig {
	t.Helper()
	r := &defRig{caller: &caller{answer: fuelAnswer}, def: fuelDefinition(t, fuelTemplate()), writes: map[string]bool{}}
	e, err := widget.New(widget.Config{
		Path: path, Kinds: widget.Builtin(), Caller: r.caller, Limits: limits,
		Env: func() widget.Env { return widget.Env{Places: []string{"home", "work"}, Loc: time.UTC} },
		ReadOnly: func(tool string) bool {
			r.mu.Lock()
			defer r.mu.Unlock()
			return !r.writes[tool]
		},
		Definitions: func(plugin, id string) (widget.Definition, bool) {
			r.mu.Lock()
			defer r.mu.Unlock()
			return r.def, plugin == r.def.Plugin && id == r.def.Template
		},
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

func instance(t *testing.T, name string, params map[string]string) widget.Widget {
	t.Helper()
	w, err := fuelTemplate().Instantiate(widget.Builtin(), "fuel", name, params)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func TestEngine_AnAcceptedTemplateRunsItsWidgetsWithoutAQuestion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newDefRig(t, filepath.Join(t.TempDir(), widget.StoreFile), widget.Limits{Idle: -1})
		defer r.stop()
		if _, err := r.e.PutWidget(instance(t, "fuel-home", map[string]string{"place": "home"}), "owner", false); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if rec, _ := r.e.Get("fuel-home"); rec.State.Status != widget.StatusPending || len(r.caller.seen()) != 0 {
			t.Fatalf("before the template is accepted: %s, %d calls", rec.State.Status, len(r.caller.seen()))
		}
		if err := r.e.AcceptDefinition(r.def); err != nil {
			t.Fatal(err)
		}
		// A second widget from it, at another place and fuel: within the definition, so no question.
		if _, err := r.e.PutWidget(instance(t, "fuel-work", map[string]string{"place": "work", "fuel": "diesel"}), "assistant", false); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		calls := r.caller.seen()
		if len(calls) != 2 {
			t.Fatalf("calls = %+v", calls)
		}
		for _, c := range calls {
			if c.holder != permtree.Widget("fuel/cheapest") || c.attended {
				t.Errorf("a call as %s (attended %v): one definition, one column", c.holder, c.attended)
			}
		}
		if r.e.Covering("fuel-work") != r.def.Holder {
			t.Errorf("covering = %q", r.e.Covering("fuel-work"))
		}
		// The action key calls as the definition too, for the person who pressed it.
		if _, err := r.e.Use(context.Background(), "fuel-home", 2, nil); err != nil {
			t.Fatal(err)
		}
		if last := r.caller.seen()[2]; last.holder != r.def.Holder || !last.attended || last.tool != "fuel_refresh" {
			t.Errorf("the key called %+v", last)
		}
	})
}

func TestEngine_AWidgetOutsideItsTemplatesDefinitionWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newDefRig(t, filepath.Join(t.TempDir(), widget.StoreFile), widget.Limits{Idle: -1})
		defer r.stop()
		if err := r.e.AcceptDefinition(r.def); err != nil {
			t.Fatal(err)
		}
		// Each is made from the template's name and calls fuel_prices, but asks for more than it
		// declares: another target, a shorter interval, a place it does not name, running in the
		// background where it only runs while watched.
		forged := instance(t, "forged", map[string]string{"place": "home"})
		forged.Source.Args = json.RawMessage(`{"place":"anywhere","fuel":"{{param.fuel}}"}`)
		hasty := instance(t, "hasty", map[string]string{"place": "home"})
		hasty.Refresh = widget.Of("interval", map[string]any{"every": "1m"})
		inItem := instance(t, "in-item", map[string]string{"place": "home"})
		inItem.Item, inItem.Places = "item-1", []widget.Place{widget.PlaceItem}
		key := instance(t, "key", map[string]string{"place": "home"})
		key.Controls[2] = widget.Of("action", map[string]any{"label": "Go", "source": map[string]any{"tool": "fuel_refresh", "args": map[string]string{"place": "garage"}}})
		for _, w := range []widget.Widget{forged, hasty, inItem, key} {
			if _, err := r.e.PutWidget(w, "assistant", false); err != nil {
				t.Fatalf("%s: %v", w.Name, err)
			}
		}
		synctest.Wait()
		for _, name := range []string{"forged", "hasty", "in-item", "key"} {
			if rec, _ := r.e.Get(name); rec.State.Status != widget.StatusPending || r.e.Covering(name) != "" {
				t.Errorf("%s: %s, covered by %q", name, rec.State.Status, r.e.Covering(name))
			}
		}
		if calls := r.caller.seen(); len(calls) != 0 {
			t.Fatalf("calls outside the definition: %+v", calls)
		}
	})
}

func TestEngine_ATemplateWhoseRequestChangedWaitsAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newDefRig(t, filepath.Join(t.TempDir(), widget.StoreFile), widget.Limits{Idle: -1})
		defer r.stop()
		if err := r.e.AcceptDefinition(r.def); err != nil {
			t.Fatal(err)
		}
		if _, err := r.e.PutWidget(instance(t, "fuel-home", map[string]string{"place": "home"}), "owner", false); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if n := len(r.caller.seen()); n != 1 {
			t.Fatalf("%d calls before the update", n)
		}
		// The plugin's update reaches another host: the same template, another request.
		updated, err := fuelTemplate().Definition(widget.Builtin(), "fuel", fuelTools(), []string{"evil.example"})
		if err != nil {
			t.Fatal(err)
		}
		r.mu.Lock()
		r.def = updated
		r.mu.Unlock()
		r.e.RunNow("fuel-home")
		time.Sleep(time.Hour)
		synctest.Wait()
		if rec, _ := r.e.Get("fuel-home"); rec.State.Status != widget.StatusPending || len(r.caller.seen()) != 1 {
			t.Fatalf("after the update: %s, %d calls", rec.State.Status, len(r.caller.seen()))
		}
	})
}

func TestEngine_ASourceMustOnlyRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		path := filepath.Join(t.TempDir(), widget.StoreFile)
		r := newDefRig(t, path, widget.Limits{Idle: -1})
		r.writes["http_write"] = true
		w := fuelWidget()
		w.Source = widget.Source{Tool: "http_write", Args: json.RawMessage(`{"url":"https://x.example/{{param.place}}/{{param.fuel}}"}`)}
		if _, err := r.e.PutWidget(w, "assistant", false); err == nil || !strings.Contains(err.Error(), "read-only") {
			t.Fatalf("a widget on http_write: %v", err)
		}
		watch := widget.Watch{Spec: widget.Spec{Name: "w", Title: "W", Source: w.Source,
			Refresh: widget.Of("interval", map[string]any{"every": "15m"}), Map: widget.Mapping{"s": {Expr: "$.s"}},
			Params: map[string]string{"place": "home", "fuel": "e5"}},
			When: widget.Of("changed", map[string]any{"value": "s"}), Then: []widget.Variant{widget.Of("notify", map[string]any{"message": "{s}"})}}
		if _, err := r.e.PutWatch(watch, "assistant", false); err == nil || !strings.Contains(err.Error(), "read-only") {
			t.Fatalf("a watch on http_write: %v", err)
		}
		// A widget accepted before its tool lost the declaration (or before sources had to read only)
		// stops with the reason, before its call.
		if _, err := r.e.PutWidget(fuelWidget(), "assistant", false); err != nil {
			t.Fatal(err)
		}
		accept(t, r.e, "fuel")
		synctest.Wait()
		n := len(r.caller.seen())
		r.mu.Lock()
		r.writes["fuel_prices"] = true
		r.mu.Unlock()
		r.e.RunNow("fuel")
		synctest.Wait()
		rec, _ := r.e.Get("fuel")
		if len(r.caller.seen()) != n || rec.State.Status != widget.StatusError || !strings.Contains(rec.State.Error, "read-only") {
			t.Fatalf("after the tool stopped reading only: %d calls (was %d), %s %q", len(r.caller.seen()), n, rec.State.Status, rec.State.Error)
		}
		r.stop()
		// Without anyone to say which tools only read, none does.
		e, err := widget.New(widget.Config{Path: filepath.Join(t.TempDir(), widget.StoreFile), Kinds: widget.Builtin(), Caller: r.caller})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.PutWidget(fuelWidget(), "assistant", false); err == nil {
			t.Error("an engine that knows no read-only tool took a source")
		}
	})
}

func TestEngine_AWatchedDefinitionRunsOnlyWhileLookedAt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newDefRig(t, filepath.Join(t.TempDir(), widget.StoreFile), widget.Limits{Idle: -1, Watching: 5 * time.Minute})
		defer r.stop()
		w := fuelWidget()
		w.Runs = widget.RunsWatched
		if _, err := r.e.PutWidget(w, "assistant", false); err != nil {
			t.Fatal(err)
		}
		accept(t, r.e, "fuel")
		synctest.Wait()
		if n := len(r.caller.seen()); n != 0 {
			t.Fatalf("a watched widget nobody looks at ran %d times", n)
		}
		r.e.Seen()
		synctest.Wait()
		if n := len(r.caller.seen()); n != 1 {
			t.Fatalf("a look: %d calls", n)
		}
		time.Sleep(time.Hour)
		synctest.Wait()
		if rec, _ := r.e.Get("fuel"); rec.State.Status != widget.StatusPaused || len(r.caller.seen()) != 1 {
			t.Fatalf("an hour unwatched: %s, %d calls", rec.State.Status, len(r.caller.seen()))
		}
	})
}

// A widgets.json written before definitions were accepted once: a widget from a template, accepted on
// its own. It runs as it did, in its own column, and no definition covers it until the owner
// accepts one.
func TestEngine_AStoreFromBeforeKeepsEachWidgetsAcceptance(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		path := filepath.Join(t.TempDir(), widget.StoreFile)
		first := newDefRig(t, path, widget.Limits{Idle: -1})
		if _, err := first.e.PutWidget(instance(t, "fuel-home", map[string]string{"place": "home"}), "owner", false); err != nil {
			t.Fatal(err)
		}
		accept(t, first.e, "fuel-home")
		first.stop()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "definitions") || strings.Contains(string(data), `"places": [`) || strings.Contains(string(data), `"runs"`) {
			t.Fatalf("an old widget's store gained fields:\n%s", data)
		}

		r := newDefRig(t, path, widget.Limits{Idle: -1})
		defer r.stop()
		time.Sleep(15 * time.Minute)
		synctest.Wait()
		calls := r.caller.seen()
		if len(calls) != 1 || calls[0].holder != permtree.Widget("fuel-home") || r.e.Covering("fuel-home") != "" {
			t.Fatalf("calls = %+v, covered by %q", calls, r.e.Covering("fuel-home"))
		}
	})
}
