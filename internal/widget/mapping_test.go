package widget_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/internal/widget"
)

const stations = `{"ok":true,"stations":[
 {"name":"Aral Hauptstr.","e5":1.659,"diesel":1.549,"open":true},
 {"name":"Shell\u0007 Ring","e5":"1,689","diesel":null,"open":false},
 {"name":"Jet","e5":1.629,"open":true}
]}`

func mustMap(t *testing.T, m widget.Mapping, answer string) widget.Values {
	t.Helper()
	doc, err := widget.ParseAnswer(answer)
	if err != nil {
		t.Fatal(err)
	}
	vs, err := m.Apply(doc, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	return vs
}

func TestMapping_SelectorsAndFilters(t *testing.T) {
	vs := mustMap(t, widget.Mapping{
		"first":   {Expr: "$.stations[0].e5 | number:2"},
		"last":    {Expr: "$.stations[-1].name | upper"},
		"cheap":   {Expr: "$.stations[*].e5 | min"},
		"count":   {Expr: "$.stations[*] | count"},
		"names":   {Expr: "$.stations[*].name | join:' / '"},
		"missing": {Expr: "$.nothing.here[3] | default:'—'"},
		"quoted":  {Expr: `$["stations"][1]["e5"] | number`},
		"rows": {Each: "$.stations[*]", Fields: map[string]string{
			"name": "@.name", "price": "@.e5 | number:3",
		}, Max: 2},
	}, stations)

	want := map[string]any{"first": 1.66, "last": "JET", "cheap": 1.629, "count": 3.0, "missing": "—", "quoted": 1.689}
	for k, v := range want {
		if vs[k] != v {
			t.Errorf("%s = %#v, want %#v", k, vs[k], v)
		}
	}
	if !strings.Contains(vs["names"].(string), "Shell Ring") {
		t.Errorf("a control character survived: %q", vs["names"])
	}
	rows := vs["rows"].([]any)
	if len(rows) != 2 || rows[1].(map[string]any)["price"] != 1.689 {
		t.Errorf("rows = %#v", rows)
	}
}

func TestMapping_PlainTextAnswerIsTheRoot(t *testing.T) {
	vs := mustMap(t, widget.Mapping{"line": {Expr: "$ | truncate:5"}}, "Berlin: ☀️ +21°C")
	if vs["line"] != "Berli…" {
		t.Errorf("line = %#v", vs["line"])
	}
}

func TestMapping_Times(t *testing.T) {
	berlin, _ := time.LoadLocation("Europe/Berlin")
	doc, _ := widget.ParseAnswer(`{"when":"2026-07-01T06:05:00Z","unix":1782885900}`)
	vs, err := widget.Mapping{
		"hm":   {Expr: "$.when | time"},
		"date": {Expr: "$.unix | date"},
		"iso":  {Expr: "$.unix | iso"},
	}.Apply(doc, berlin)
	if err != nil {
		t.Fatal(err)
	}
	if vs["hm"] != "08:05" || vs["date"] != "2026-07-01" || !strings.HasSuffix(vs["iso"].(string), "+02:00") {
		t.Errorf("times = %#v", vs)
	}
}

// The mapping is data over hostile answers: what it refuses it refuses at parse time, and what an
// answer carries cannot make it run long, grow without bound or smuggle control characters out.
func TestMapping_Adversarial(t *testing.T) {
	bad := []string{
		"",                                     // no selector
		"stations[0]",                          // no root
		"$.a[*][*][*][*]",                      // too many wildcards
		"$." + strings.Repeat("a.", 200) + "b", // too long
		"$.a | exec:'rm -rf'",                  // no such filter
		"$.a | number:99",                      // decimals out of range
		"$.a | truncate:0",                     // bad length
		"$.a[999999]",                          // index out of range
		"$.a[",                                 // unclosed
		"$.a\x00",                              // control character
		"$.a | upper:x",                        // argument where none is taken
		"@.a",                                  // relative outside an each
	}
	for _, expr := range bad {
		if _, err := (widget.Mapping{"v": {Expr: expr}}).Compile(); err == nil {
			t.Errorf("%q compiled", expr)
		}
	}
	if _, err := (widget.Mapping{"Bad Name": {Expr: "$"}}).Compile(); err == nil {
		t.Error("a bad value name compiled")
	}

	// Too large to read at all.
	if _, err := widget.ParseAnswer(strings.Repeat("x", 2<<20)); err == nil {
		t.Error("a 2 MiB answer was read")
	}

	// A fan-out beyond the result bound is an error, not a big value.
	wide := `{"a":[` + strings.TrimSuffix(strings.Repeat(`[1,2,3,4,5,6,7,8,9,10,11],`, 120), ",") + `]}`
	doc, _ := widget.ParseAnswer(wide)
	if _, err := (widget.Mapping{"v": {Expr: "$.a[*][*]"}}).Apply(doc, time.UTC); err == nil {
		t.Error("1320 results were produced")
	}

	// Deep nesting and odd types are read as nothing, not crashed on.
	deep := strings.Repeat(`{"a":`, 5000) + "1" + strings.Repeat("}", 5000)
	doc, err := widget.ParseAnswer(deep)
	if err != nil {
		t.Fatal(err)
	}
	vs, err := (widget.Mapping{"v": {Expr: "$.a.a.a.b | number"}, "w": {Expr: "$[0]"}}).Apply(doc, time.UTC)
	if err != nil || vs["v"] != nil || vs["w"] != nil {
		t.Errorf("deep = %#v, %v", vs, err)
	}

	// Text is cleaned and cut, whatever the answer says.
	long := `{"s":"` + strings.Repeat("ab", 1000) + `‮\u0000\n x"}`
	doc, _ = widget.ParseAnswer(long)
	vs, err = (widget.Mapping{"s": {Expr: "$.s"}}).Apply(doc, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	s := vs["s"].(string)
	if len([]rune(s)) > 500 || strings.ContainsAny(s, "‮\x00\n ") {
		t.Errorf("text not cleaned: %d runes", len([]rune(s)))
	}

	// Numbers that are not numbers are nothing.
	doc, _ = widget.ParseAnswer(`{"n":"NaN","i":"1e999"}`)
	vs, _ = (widget.Mapping{"n": {Expr: "$.n | number"}, "i": {Expr: "$.i | number"}}).Apply(doc, time.UTC)
	if vs["n"] != nil || vs["i"] != nil {
		t.Errorf("NaN/Inf read as %#v", vs)
	}
}

func TestBinding_JSON(t *testing.T) {
	var m widget.Mapping
	if err := json.Unmarshal([]byte(`{"p":"$.a","l":{"each":"$.b[*]","fields":{"x":"@.x"}}}`), &m); err != nil {
		t.Fatal(err)
	}
	if m["p"].Expr != "$.a" || m["l"].Each != "$.b[*]" {
		t.Fatalf("decoded %#v", m)
	}
	out, _ := json.Marshal(m)
	var back widget.Mapping
	if err := json.Unmarshal(out, &back); err != nil || back["p"].Expr != "$.a" || back["l"].Fields["x"] != "@.x" {
		t.Fatalf("round trip %s: %v", out, err)
	}
	if err := json.Unmarshal([]byte(`{"l":{"each":"$.b[*]","feilds":{}}}`), &m); err == nil {
		t.Error("an unknown field in an each was accepted")
	}
}
