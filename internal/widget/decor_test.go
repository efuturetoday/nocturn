package widget_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/internal/widget"
)

// sky is a weather code and whether it is day, looked up as Open-Meteo's template does it.
func sky() widget.Binding {
	return widget.Binding{
		Lookup: widget.Selectors{"$.now.code", "$.now.day"},
		Table: map[string]string{
			"0/0, 1/0": "moon",
			"0,1":      "sun",
			"2":        "cloud-sun",
			"61,63,65": "cloud-rain",
			"95":       "cloud-lightning",
		},
		Otherwise: "cloud",
	}
}

// A lookup gives the template's own words for what the answer says: the longest key the answer's
// key is or begins with by whole parts, else Otherwise. Nothing the answer says reaches the value.
func TestMapping_Lookup(t *testing.T) {
	m := widget.Mapping{"sky": sky()}
	for answer, want := range map[string]string{
		`{"now":{"code":0,"day":1}}`:          "sun",
		`{"now":{"code":0,"day":0}}`:          "moon",
		`{"now":{"code":1,"day":0}}`:          "moon",
		`{"now":{"code":"63","day":1}}`:       "cloud-rain",
		`{"now":{"code":63}}`:                 "cloud-rain",
		`{"now":{"code":95,"day":0}}`:         "cloud-lightning",
		`{"now":{"code":"rain","day":1}}`:     "cloud",
		`{"now":{"code":"0/0","day":"x"}}`:    "cloud",
		`{"now":{}}`:                          "cloud",
		`{"now":{"code":[61, 0],"day":true}}`: "cloud-rain",
	} {
		if got := mustMap(t, m, answer)["sky"]; got != want {
			t.Errorf("%s: sky = %#v, want %q", answer, got, want)
		}
	}

	none := sky()
	none.Otherwise = ""
	if got := mustMap(t, widget.Mapping{"sky": none}, `{"now":{"code":3}}`)["sky"]; got != "" {
		t.Errorf("no match without otherwise = %#v, want empty text", got)
	}

	words, ok := m.Results("sky")
	if !ok || strings.Join(words, " ") != "cloud cloud-lightning cloud-rain cloud-sun moon sun" {
		t.Errorf("results = %v, %v", words, ok)
	}
	if _, ok := (widget.Mapping{"t": {Expr: "$.t"}}).Results("t"); ok {
		t.Error("a selector reported results")
	}
}

// A lookup is refused at parse time for anything its words would have to guess at.
func TestMapping_LookupRefused(t *testing.T) {
	bad := map[string]widget.Binding{
		"no table":            {Lookup: widget.Selectors{"$.a"}},
		"no selector":         {Table: map[string]string{"a": "b"}},
		"five selectors":      {Lookup: widget.Selectors{"$.a", "$.b", "$.c", "$.d", "$.e"}, Table: map[string]string{"a": "b"}},
		"a list as key":       {Lookup: widget.Selectors{"$.a[*]"}, Table: map[string]string{"a": "b"}},
		"relative key":        {Lookup: widget.Selectors{"@.a"}, Table: map[string]string{"a": "b"}},
		"bad selector":        {Lookup: widget.Selectors{"a"}, Table: map[string]string{"a": "b"}},
		"key with more parts": {Lookup: widget.Selectors{"$.a"}, Table: map[string]string{"a/b": "c"}},
		"key twice":           {Lookup: widget.Selectors{"$.a"}, Table: map[string]string{"a,b": "c", "b": "d"}},
		"empty alternative":   {Lookup: widget.Selectors{"$.a"}, Table: map[string]string{"a,": "c"}},
		"two lines":           {Lookup: widget.Selectors{"$.a"}, Table: map[string]string{"a": "c\nd"}},
		"long word":           {Lookup: widget.Selectors{"$.a"}, Table: map[string]string{"a": strings.Repeat("w", 65)}},
		"lookup and each":     {Lookup: widget.Selectors{"$.a"}, Table: map[string]string{"a": "b"}, Each: "$.l[*]", Fields: map[string]string{"x": "@.x"}},
	}
	for name, b := range bad {
		if _, err := (widget.Mapping{"v": b}).Compile(); err == nil {
			t.Errorf("%s: compiled", name)
		}
	}
}

func TestLookup_JSON(t *testing.T) {
	var m widget.Mapping
	src := `{"one":{"lookup":"$.a","table":{"1":"rain"}},"two":{"lookup":["$.a","$.b"],"table":{"1/0":"x"},"otherwise":"y"}}`
	if err := json.Unmarshal([]byte(src), &m); err != nil {
		t.Fatal(err)
	}
	if len(m["one"].Lookup) != 1 || len(m["two"].Lookup) != 2 || m["two"].Otherwise != "y" {
		t.Fatalf("decoded %#v", m)
	}
	out, _ := json.Marshal(m)
	if !strings.Contains(string(out), `"lookup":"$.a"`) || !strings.Contains(string(out), `"lookup":["$.a","$.b"]`) {
		t.Errorf("encoded %s", out)
	}
	if err := json.Unmarshal([]byte(`{"l":{"lookup":"$.a","tabel":{}}}`), &m); err == nil {
		t.Error("an unknown field in a lookup was accepted")
	}
}

// weatherTemplate is a stat whose glyph and ambience its mapping chooses.
func weatherTemplate(view map[string]any) widget.Template {
	return widget.Template{
		ID: "now", Title: "Weather",
		Params:  json.RawMessage(`{"type":"object","properties":{"place":{"type":"string","default":"home","maxLength":40}}}`),
		Source:  widget.Source{Tool: "prices", Args: json.RawMessage(`{"place":"{{param.place}}"}`)},
		Refresh: widget.Of("interval", map[string]any{"every": "30m"}),
		Map: widget.Mapping{
			"temp": {Expr: "$.now.temp"},
			"text": {Expr: "$.now.text"},
			"sky":  sky(),
			"rain": {Lookup: widget.Selectors{"$.now.code"}, Table: map[string]string{"61,63,65": "rain", "95": "storm"}},
		},
		View:     widget.Of("stat", view),
		Controls: []widget.Variant{widget.Of("picker", map[string]any{"param": "place", "places": true})},
		Demo:     json.RawMessage(`{"now":{"temp":7.4,"code":61,"day":1,"text":"Light rain"}}`),
	}
}

// A template's decor is held to the sets before anything runs: a fixed name of the set, or a lookup
// whose every word is one. A plain selector would let an answer name the drawing, and is refused.
func TestTemplate_DecorIsFromTheSets(t *testing.T) {
	k := widget.Builtin()
	ok := weatherTemplate(map[string]any{"value": "temp", "glyph": map[string]string{"from": "sky"}, "ambient": map[string]string{"from": "rain"}})
	if err := ok.Validate(k, "weather", fuelTools()); err != nil {
		t.Fatalf("a valid decor refused: %v", err)
	}
	fixed := weatherTemplate(map[string]any{"value": "temp", "glyph": "train-front"})
	if err := fixed.Validate(k, "weather", fuelTools()); err != nil {
		t.Fatalf("a fixed glyph refused: %v", err)
	}

	for name, view := range map[string]map[string]any{
		"unknown fixed glyph":    {"value": "temp", "glyph": "sunny"},
		"unknown fixed ambience": {"value": "temp", "ambient": "hail"},
		"glyph from a selector":  {"value": "temp", "glyph": map[string]string{"from": "text"}},
		"glyph from nothing":     {"value": "temp", "glyph": map[string]string{"from": "nope"}},
		"a word not a glyph":     {"value": "temp", "glyph": map[string]string{"from": "rain"}},
		"a word not an ambience": {"value": "temp", "ambient": map[string]string{"from": "sky"}},
		"empty from":             {"value": "temp", "glyph": map[string]string{"from": ""}},
		"unknown key":            {"value": "temp", "glyph": map[string]string{"form": "sky"}},
	} {
		if err := weatherTemplate(view).Validate(k, "weather", fuelTools()); err == nil {
			t.Errorf("%s: validated", name)
		}
	}
}

// The decor is in the model a surface draws: the preview from the demo answer as a widget's run.
func TestTemplate_DecorRendered(t *testing.T) {
	k := widget.Builtin()
	tpl := weatherTemplate(map[string]any{"value": "temp", "caption": "text", "glyph": map[string]string{"from": "sky"}, "ambient": map[string]string{"from": "rain"}})
	p, err := tpl.Preview(k, time.Now(), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	m := p.Model.(widget.StatModel)
	if m.Glyph != widget.Glyph("cloud-rain") || m.Ambient != widget.AmbientRain {
		t.Fatalf("decor = %+v, want cloud-rain and rain", m.Decor)
	}
	out, _ := json.Marshal(m)
	if !strings.Contains(string(out), `"glyph":"cloud-rain","ambient":"rain"`) {
		t.Errorf("model = %s, want the decor beside the figure", out)
	}

	// A sky the ambience table has no word for: a glyph and no ambience.
	tpl.Demo = json.RawMessage(`{"now":{"temp":3,"code":0,"day":0,"text":"Clear sky"}}`)
	p, err = tpl.Preview(k, time.Now(), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if m := p.Model.(widget.StatModel); m.Glyph != widget.Glyph("moon") || m.Ambient != "" {
		t.Errorf("clear night = %+v", m.Decor)
	}
	if out, _ := json.Marshal(p.Model); strings.Contains(string(out), "ambient") {
		t.Errorf("an empty ambience was sent: %s", out)
	}
}

// Every glance carries decor the same way.
func TestDecor_EveryGlance(t *testing.T) {
	k := widget.Builtin()
	m := widget.Mapping{"at": {Expr: "$.at"}, "state": {Expr: "$.state"}}
	answer, _ := widget.ParseAnswer(`{"at":"2026-11-30T08:00:00Z","state":"delivered"}`)
	values, err := m.Apply(answer, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	for kind, cfg := range map[string]map[string]any{
		"countdown": {"at": "at", "glyph": "train-front"},
		"status":    {"state": "state", "glyph": "package", "ambient": "sun"},
	} {
		v, err := k.Views.Build(widget.Of(kind, cfg))
		if err != nil {
			t.Fatal(err)
		}
		if err := v.Validate(m); err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		model, _ := v.Render(widget.Frame{Values: values, Now: time.Now()})
		out, _ := json.Marshal(model)
		if !strings.Contains(string(out), `"glyph":"`+cfg["glyph"].(string)+`"`) {
			t.Errorf("%s: model %s carries no glyph", kind, out)
		}
	}
}
