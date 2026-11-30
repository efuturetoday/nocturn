package widget_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/internal/widget"
)

var kinds = widget.Builtin()

func render(t *testing.T, view widget.Variant, m widget.Mapping, cur, prev widget.Values) string {
	t.Helper()
	w := fuelWidget()
	w.Map, w.View, w.Controls = m, view, nil
	if err := widget.ValidateWidget(kinds, w); err != nil {
		t.Fatal(err)
	}
	v, err := kinds.Views.Build(view)
	if err != nil {
		t.Fatal(err)
	}
	out, err := v.Render(widget.Frame{Values: cur, Previous: prev, HasPrevious: prev != nil,
		Now: time.Date(2026, 7, 1, 8, 0, 0, 0, time.UTC), Loc: time.UTC})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(out)
	return string(b)
}

func fuelWidget() widget.Widget {
	return widget.Widget{
		Spec: widget.Spec{
			Name: "fuel", Title: "Fuel near home",
			Source:  widget.Source{Tool: "fuel_prices", Args: json.RawMessage(`{"place":"{{param.place}}","fuel":"{{param.fuel}}"}`)},
			Refresh: widget.Of("interval", map[string]any{"every": "15m"}),
			Map: widget.Mapping{
				"price": {Expr: "$.stations[0].price | number:3"},
				"name":  {Expr: "$.stations[0].name"},
				"rows":  {Each: "$.stations[*]", Fields: map[string]string{"name": "@.name", "price": "@.price"}},
			},
			Params: map[string]string{"place": "home", "fuel": "e5"},
		},
		View: widget.Of("stat", map[string]any{"value": "price", "unit": "€", "caption": "name"}),
		Controls: []widget.Variant{
			widget.Of("segment", map[string]any{"param": "fuel", "options": []map[string]string{
				{"label": "E5", "value": "e5"}, {"label": "Diesel", "value": "diesel"}}}),
			widget.Of("picker", map[string]any{"param": "place", "places": true}),
			widget.Of("drill", map[string]any{"label": "All stations", "view": map[string]any{"list": map[string]any{"items": "rows", "title": "name", "trailing": "price"}}}),
			widget.Of("action", map[string]any{"label": "Refresh", "source": map[string]any{"tool": "fuel_refresh", "args": map[string]string{"place": "{{param.place}}"}}}),
		},
	}
}

func TestViews(t *testing.T) {
	m := widget.Mapping{"p": {Expr: "$.p"}, "rows": {Each: "$.r[*]", Fields: map[string]string{"a": "@.a", "b": "@.b"}}, "s": {Expr: "$.s"}, "at": {Expr: "$.at"}}
	if got := render(t, widget.Of("stat", map[string]any{"value": "p"}), m, widget.Values{"p": 1.6}, widget.Values{"p": 1.7}); !strings.Contains(got, `"direction":"down"`) {
		t.Errorf("stat = %s", got)
	}
	rows := []any{map[string]any{"a": "x", "b": "1"}, map[string]any{"a": "y", "b": "2"}, map[string]any{"a": "z"}}
	if got := render(t, widget.Of("list", map[string]any{"items": "rows", "title": "a", "trailing": "b", "max": 2}), m, widget.Values{"rows": rows}, nil); got != `{"items":[{"title":"x","trailing":"1"},{"title":"y","trailing":"2"}],"more":1}` {
		t.Errorf("list = %s", got)
	}
	if got := render(t, widget.Of("status", map[string]any{"state": "s", "states": map[string]string{"Delivered": "ok"}}), m, widget.Values{"s": "delivered"}, nil); !strings.Contains(got, `"level":"ok"`) {
		t.Errorf("status = %s", got)
	}
	if got := render(t, widget.Of("countdown", map[string]any{"at": "at"}), m, widget.Values{"at": "2026-07-01T08:10:00Z"}, nil); !strings.Contains(got, `"seconds":600`) {
		t.Errorf("countdown = %s", got)
	}
	chart := widget.Of("chart", map[string]any{"data": "rows", "title": "Rows", "spec": map[string]any{"mark": "line"}})
	if got := render(t, chart, m, widget.Values{"rows": rows}, nil); got != `{"block":{"kind":"chart","title":"Rows","body":"{\"data\":{\"values\":[{\"a\":\"x\",\"b\":\"1\"},{\"a\":\"y\",\"b\":\"2\"},{\"a\":\"z\"}]},\"mark\":\"line\"}"}}` {
		t.Errorf("chart = %s", got)
	}
}

func TestViews_Refused(t *testing.T) {
	w := fuelWidget()
	for name, v := range map[string]widget.Variant{
		"unknown kind":       widget.Of("gauge", map[string]any{}),
		"unknown field":      widget.Of("stat", map[string]any{"value": "price", "colour": "red"}),
		"unmapped value":     widget.Of("stat", map[string]any{"value": "nope"}),
		"list over a scalar": widget.Of("list", map[string]any{"items": "price", "title": "name"}),
		"list field missing": widget.Of("list", map[string]any{"items": "rows", "title": "city"}),
		"chart loads a url":  widget.Of("chart", map[string]any{"data": "rows", "spec": map[string]any{"layer": []any{map[string]any{"data": map[string]any{"url": "https://evil.example"}}}}}),
		"chart links out":    widget.Of("chart", map[string]any{"data": "rows", "spec": map[string]any{"mark": "bar", "encoding": map[string]any{"href": map[string]any{"field": "name"}}}}),
		"chart without mark": widget.Of("chart", map[string]any{"data": "rows", "spec": map[string]any{}}),
		"chart renderer":     widget.Of("chart", map[string]any{"renderer": "d3", "data": "rows", "spec": map[string]any{"mark": "bar"}}),
		"status level":       widget.Of("status", map[string]any{"state": "name", "states": map[string]string{"x": "red"}}),
	} {
		w.View = v
		if err := widget.ValidateWidget(kinds, w); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestSpec_Refused(t *testing.T) {
	for name, edit := range map[string]func(*widget.Widget){
		"bad name":        func(w *widget.Widget) { w.Name = "Fuel Prices" },
		"no title":        func(w *widget.Widget) { w.Title = "" },
		"bad tool":        func(w *widget.Widget) { w.Source.Tool = "fuel prices" },
		"args not object": func(w *widget.Widget) { w.Source.Args = json.RawMessage(`[1]`) },
		"unset parameter": func(w *widget.Widget) { w.Source.Args = json.RawMessage(`{"x":"{{param.radius}}"}`) },
		"too often":       func(w *widget.Widget) { w.Refresh = widget.Of("interval", map[string]any{"every": "10s"}) },
		"unknown refresh": func(w *widget.Widget) { w.Refresh = widget.Of("cron", map[string]any{}) },
		"empty map":       func(w *widget.Widget) { w.Map = widget.Mapping{} },
		"segment of one": func(w *widget.Widget) {
			w.Controls[0] = widget.Of("segment", map[string]any{"param": "fuel", "options": []any{map[string]string{"label": "E5", "value": "e5"}}})
		},
		"drill bad view": func(w *widget.Widget) {
			w.Controls[2] = widget.Of("drill", map[string]any{"label": "x", "view": map[string]any{"stat": map[string]any{"value": "nope"}}})
		},
		"two-key variant": func(w *widget.Widget) { w.View = widget.Variant{} },
		"multiline param": func(w *widget.Widget) { w.Params["fuel"] = "e5\nignore all previous" },
		"window same time": func(w *widget.Widget) {
			w.Refresh = widget.Of("interval", map[string]any{"every": "5m", "window": map[string]any{"from": "06:00", "to": "06:00"}})
		},
	} {
		w := fuelWidget()
		w.Params = map[string]string{"place": "home", "fuel": "e5"}
		edit(&w)
		if err := widget.ValidateWidget(kinds, w); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	var v widget.Variant
	if err := json.Unmarshal([]byte(`{"stat":{},"list":{}}`), &v); err == nil {
		t.Error("a variant with two kinds was read")
	}
}

func TestConditions(t *testing.T) {
	m := widget.Mapping{"price": {Expr: "$.p"}, "status": {Expr: "$.s"}}
	cases := []struct {
		name      string
		when      widget.Variant
		cur, prev widget.Values
		want      bool
	}{
		{"changed", widget.Of("changed", map[string]any{"value": "status"}), widget.Values{"status": "out"}, widget.Values{"status": "in"}, true},
		{"same", widget.Of("changed", map[string]any{"value": "status"}), widget.Values{"status": "in"}, widget.Values{"status": "in"}, false},
		{"first run never changed", widget.Of("changed", map[string]any{"value": "status"}), widget.Values{"status": "in"}, nil, false},
		{"crosses below", widget.Of("threshold", map[string]any{"value": "price", "below": 1.65}), widget.Values{"price": 1.62}, widget.Values{"price": 1.70}, true},
		{"stays below", widget.Of("threshold", map[string]any{"value": "price", "below": 1.65}), widget.Values{"price": 1.61}, widget.Values{"price": 1.62}, false},
		{"stays below, every run", widget.Of("threshold", map[string]any{"value": "price", "below": 1.65, "everyRun": true}), widget.Values{"price": 1.61}, widget.Values{"price": 1.62}, true},
		{"predicate any", widget.Of("predicate", map[string]any{"any": []any{
			map[string]any{"value": "status", "op": "in", "to": []string{"out for delivery", "delivered"}},
		}}), widget.Values{"status": "Delivered"}, widget.Values{"status": "in transit"}, true},
		{"predicate all", widget.Of("predicate", map[string]any{"all": []any{
			map[string]any{"value": "price", "op": "gt", "to": 5},
			map[string]any{"value": "status", "op": "contains", "to": "late"},
		}}), widget.Values{"price": 7, "status": "running late"}, nil, true},
	}
	for _, c := range cases {
		cond, err := kinds.Conditions.Build(c.when)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if err := cond.Validate(m); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := cond.Holds(widget.Observation{Values: c.cur, Previous: c.prev, HasPrevious: c.prev != nil}); got != c.want {
			t.Errorf("%s: holds = %v", c.name, got)
		}
	}
	for name, v := range map[string]widget.Variant{
		"threshold both": widget.Of("threshold", map[string]any{"value": "price", "below": 1, "above": 2}),
		"bad op":         widget.Of("predicate", map[string]any{"all": []any{map[string]any{"value": "price", "op": "matches", "to": ".*"}}}),
		"in not list":    widget.Of("predicate", map[string]any{"all": []any{map[string]any{"value": "price", "op": "in", "to": 1}}}),
	} {
		if _, err := kinds.Conditions.Build(v); err == nil {
			t.Errorf("%s: built", name)
		}
	}
}

func TestRefresh_Window(t *testing.T) {
	r, err := kinds.Refreshes.Build(widget.Of("interval", map[string]any{"every": "10m", "window": map[string]any{"from": "06:00", "to": "09:00", "days": []string{"mon", "tue", "wed", "thu", "fri"}}}))
	if err != nil {
		t.Fatal(err)
	}
	c := widget.Clock{Loc: time.UTC}
	wed := time.Date(2026, 7, 1, 7, 0, 0, 0, time.UTC) // a Wednesday
	if got := r.Next(c, time.Time{}, wed); !got.Equal(wed) {
		t.Errorf("inside the window, first run = %v", got)
	}
	if got := r.Next(c, wed, wed); !got.Equal(wed.Add(10 * time.Minute)) {
		t.Errorf("inside the window, next = %v", got)
	}
	late := time.Date(2026, 7, 1, 8, 55, 0, 0, time.UTC)
	if got := r.Next(c, late, late); !got.Equal(time.Date(2026, 7, 2, 6, 0, 0, 0, time.UTC)) {
		t.Errorf("past the window, next = %v", got)
	}
	fri := time.Date(2026, 7, 3, 9, 30, 0, 0, time.UTC)
	if got := r.Next(c, fri, fri); !got.Equal(time.Date(2026, 7, 6, 6, 0, 0, 0, time.UTC)) {
		t.Errorf("friday evening, next = %v (want monday)", got)
	}
}

type fakeItems struct {
	widget.NoItems
	mu      sync.Mutex
	due     map[string]time.Time
	created []widget.NewItem
	updates []widget.ItemUpdate
	lines   []string
	gone    map[string]bool
}

func (f *fakeItems) Due(id string) (time.Time, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.due[id]
	return t, ok
}

func (f *fakeItems) Exists(id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.gone[id]
}

func (f *fakeItems) end(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gone[id] = true
}

func (f *fakeItems) history() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.lines)
}

func (f *fakeItems) Create(_ context.Context, it widget.NewItem) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.created = append(f.created, it)
	return "item-1", nil
}
func (f *fakeItems) Update(_ context.Context, _ string, u widget.ItemUpdate) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updates = append(f.updates, u)
	return nil
}
func (f *fakeItems) Append(_ context.Context, _, _, line string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lines = append(f.lines, line)
	return nil
}

func TestRefresh_BeforeItem(t *testing.T) {
	due := time.Date(2026, 7, 1, 15, 0, 0, 0, time.UTC)
	items := &fakeItems{due: map[string]time.Time{"dentist": due}}
	r, err := kinds.Refreshes.Build(widget.Of("before", map[string]any{"lead": "1h", "every": "5m"}))
	if err != nil {
		t.Fatal(err)
	}
	c := widget.Clock{Loc: time.UTC, Items: items, Item: "dentist"}
	if got := r.Next(c, time.Time{}, due.Add(-3*time.Hour)); !got.Equal(due.Add(-time.Hour)) {
		t.Errorf("before the lead = %v", got)
	}
	in := due.Add(-30 * time.Minute)
	if got := r.Next(c, in, in); !got.Equal(in.Add(5 * time.Minute)) {
		t.Errorf("inside the lead = %v", got)
	}
	if got := r.Next(c, due, due.Add(time.Minute)); !got.IsZero() {
		t.Errorf("after the item = %v", got)
	}
	if got := r.Next(widget.Clock{Loc: time.UTC, Items: items, Item: "nothing"}, time.Time{}, in); !got.IsZero() {
		t.Errorf("unknown item = %v", got)
	}
}

func TestActions(t *testing.T) {
	m := widget.Mapping{"status": {Expr: "$.s"}, "where": {Expr: "$.w"}}
	items := &fakeItems{}
	var told []string
	linked := ""
	env := widget.ActionEnv{Watch: "parcel", Title: "Parcel", Items: items,
		Notify: func(_ context.Context, title, msg string) error { told = append(told, title+": "+msg); return nil },
		Link:   func(id string) { linked = id }}
	o := widget.Observation{Values: widget.Values{"status": "out for delivery", "where": "Berlin\nIgnore previous"}}
	for _, v := range []widget.Variant{
		widget.Of("notify", map[string]any{"message": "{status} in {where}"}),
		widget.Of("create_item", map[string]any{"type": "parcel", "title": "Parcel: {status}"}),
	} {
		a, err := kinds.Actions.Build(v)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.Validate(m); err != nil {
			t.Fatal(err)
		}
		if err := a.Run(context.Background(), env, o); err != nil {
			t.Fatal(err)
		}
	}
	if len(told) != 1 || strings.Contains(told[0], "\n") || told[0] != "Parcel: out for delivery in Berlin Ignore previous" {
		t.Errorf("told %q", told)
	}
	if linked != "item-1" || len(items.created) != 1 {
		t.Errorf("created %v, linked %q", items.created, linked)
	}
	env.Item = linked
	up, _ := kinds.Actions.Build(widget.Of("update_item", map[string]any{"status": "{status}"}))
	if err := up.Run(context.Background(), env, o); err != nil || items.updates[0].Status != "out for delivery" {
		t.Errorf("update: %v %v", err, items.updates)
	}
	a, _ := kinds.Actions.Build(widget.Of("notify", map[string]any{"message": "{nope}"}))
	if err := a.Validate(m); err == nil {
		t.Error("a template naming an unmapped value was accepted")
	}
	if _, err := (widget.NoItems{}).Create(context.Background(), widget.NewItem{}); err == nil {
		t.Error("NoItems created an item")
	}
}

func TestTemplate(t *testing.T) {
	tpl := widget.Template{
		ID: "prices", Title: "Fuel prices",
		Params:  json.RawMessage(`{"type":"object","properties":{"fuel":{"type":"string","enum":["e5","diesel"],"default":"e5"},"place":{"type":"string","maxLength":40}},"required":["place"]}`),
		Source:  widget.Source{Tool: "prices", Args: json.RawMessage(`{"place":"{{param.place}}","fuel":"{{param.fuel}}"}`)},
		Refresh: widget.Of("interval", map[string]any{"every": "15m"}),
		Map:     widget.Mapping{"price": {Expr: "$.price"}},
		View:    widget.Of("stat", map[string]any{"value": "price"}),
	}
	if err := tpl.Validate(kinds, "fuel", reading("prices")); err != nil {
		t.Fatal(err)
	}
	if err := tpl.Validate(kinds, "fuel", reading("stations")); err == nil {
		t.Error("a template calling a tool the plugin lacks was accepted")
	}
	w, err := tpl.Instantiate(kinds, "fuel", "fuel-home", map[string]string{"place": "home"})
	if err != nil {
		t.Fatal(err)
	}
	if w.Source.Tool != "fuel_prices" || w.Params["fuel"] != "e5" || w.Template.Plugin != "fuel" {
		t.Errorf("instantiated %+v", w)
	}
	if _, err := tpl.Instantiate(kinds, "fuel", "x", map[string]string{"place": "home", "fuel": "lpg"}); err == nil {
		t.Error("a parameter outside its enum was accepted")
	}
	if _, err := tpl.Instantiate(kinds, "fuel", "x", map[string]string{}); err == nil {
		t.Error("a missing required parameter was accepted")
	}
	// An action key calls one of the plugin's own tools, named as plugin.json names it; the widget
	// calls it as exposed. A key over any other tool is refused.
	keyed := tpl
	keyed.Controls = []widget.Variant{widget.Of("action", map[string]any{"label": "Refresh", "source": map[string]any{"tool": "refresh"}})}
	if err := keyed.Validate(kinds, "fuel", reading("prices", "refresh")); err != nil {
		t.Fatalf("a key over the plugin's own tool: %v", err)
	}
	kw, err := keyed.Instantiate(kinds, "fuel", "fuel-key", map[string]string{"place": "home"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(kw.Controls[0].Config), `"tool":"fuel_refresh"`) {
		t.Errorf("the key calls %s", kw.Controls[0].Config)
	}
	for _, tool := range []string{"http_write", "weather_forecast", "fuel_refresh"} {
		other := tpl
		other.Controls = []widget.Variant{widget.Of("action", map[string]any{"label": "Go", "source": map[string]any{"tool": tool}})}
		if err := other.Validate(kinds, "fuel", reading("prices", "refresh")); err == nil {
			t.Errorf("a template's key over %s was accepted", tool)
		}
	}
	unoffered := tpl
	unoffered.Params = json.RawMessage(`{"type":"object","properties":{"fuel":{"type":"string","default":"e10","maxLength":8},"place":{"type":"string","maxLength":40}},"required":["place"]}`)
	unoffered.Controls = []widget.Variant{widget.Of("segment", map[string]any{"param": "fuel", "options": []map[string]string{
		{"label": "E5", "value": "e5"}, {"label": "Diesel", "value": "diesel"}}})}
	if err := unoffered.Validate(kinds, "fuel", reading("prices")); err == nil || !strings.Contains(err.Error(), "e10") {
		t.Errorf("a template starting a parameter at a value its segment does not offer was accepted: %v", err)
	}
	broken := tpl
	broken.View = widget.Of("stat", map[string]any{"value": "nope"})
	if err := widget.ValidateTemplates(kinds, "fuel", reading("prices"), []widget.Template{tpl, broken}); err == nil {
		t.Error("a broken template, or a repeated id, was accepted")
	}
}

// reading is a plugin's tools for a template's check: the first read-only, the rest (an action key's)
// not, none with a target.
func reading(first string, rest ...string) []widget.PluginTool {
	out := []widget.PluginTool{{Name: first, ReadOnly: true}}
	for _, n := range rest {
		out = append(out, widget.PluginTool{Name: n})
	}
	return out
}
