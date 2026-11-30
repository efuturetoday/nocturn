package form_test

import (
	"encoding/json"
	"testing"

	"github.com/efuturetoday/nocturn/internal/form"
)

const fuel = `{"type":"object","properties":{
 "radius":{"type":"integer","title":"Radius (km)","minimum":1,"maximum":25,"default":5},
 "fuel":{"type":"string","enum":["e5","e10","diesel"]},
 "open":{"type":"boolean","default":true},
 "api":{"type":"string","format":"uri"}
},"required":["fuel"]}`

func TestSchema(t *testing.T) {
	s, err := form.Parse(json.RawMessage(fuel))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Check(map[string]string{"fuel": "e5", "radius": "10"}); err != nil {
		t.Fatalf("valid values refused: %v", err)
	}
	for name, v := range map[string]map[string]string{
		"missing required": {"radius": "3"},
		"out of range":     {"fuel": "e5", "radius": "40"},
		"not an integer":   {"fuel": "e5", "radius": "2.5"},
		"not in enum":      {"fuel": "lpg"},
		"undeclared":       {"fuel": "e5", "colour": "red"},
		"bad url":          {"fuel": "e5", "api": "ftp://x"},
		"control char":     {"fuel": "e5\n"},
		"bad bool":         {"fuel": "e5", "open": "yes"},
	} {
		if err := s.Check(v); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	typed := s.Typed(map[string]string{"fuel": "diesel"})
	if typed["radius"] != 5.0 || typed["open"] != true || typed["fuel"] != "diesel" {
		t.Errorf("typed = %#v", typed)
	}
	if err := s.Check(s.Sample()); err != nil {
		t.Errorf("the sample does not pass: %v", err)
	}
}

func TestSchema_Refused(t *testing.T) {
	for name, raw := range map[string]string{
		"not an object":    `{"type":"array","properties":{"a":{"type":"string"}}}`,
		"nested":           `{"type":"object","properties":{"a":{"type":"object"}}}`,
		"unknown keyword":  `{"type":"object","properties":{"a":{"type":"string","pattern":".*"}}}`,
		"bad default":      `{"type":"object","properties":{"a":{"type":"integer","default":"x"}}}`,
		"min above max":    `{"type":"object","properties":{"a":{"type":"number","minimum":5,"maximum":1}}}`,
		"required missing": `{"type":"object","properties":{"a":{"type":"string"}},"required":["b"]}`,
		"bad name":         `{"type":"object","properties":{"A b":{"type":"string"}}}`,
		"no properties":    `{"type":"object","properties":{}}`,
		"order unknown":    `{"type":"object","properties":{"a":{"type":"string"}},"order":["b"]}`,
		"order twice":      `{"type":"object","properties":{"a":{"type":"string"}},"order":["a","a"]}`,
	} {
		if _, err := form.Parse(json.RawMessage(raw)); err == nil {
			t.Errorf("%s: parsed", name)
		}
	}
}

func TestSchema_Ordered(t *testing.T) {
	s, err := form.Parse(json.RawMessage(`{"type":"object","properties":{
 "url":{"type":"string"},"collection":{"type":"string"},"organization":{"type":"string"},"b":{"type":"string"},"a":{"type":"string"}
},"required":["collection","a","url"],"order":["url","collection","organization"]}`))
	if err != nil {
		t.Fatal(err)
	}
	got := s.Ordered()
	want := []string{"url", "collection", "organization", "a", "b"}
	if len(got) != len(want) {
		t.Fatalf("ordered = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ordered = %v, want %v", got, want)
		}
	}
}
