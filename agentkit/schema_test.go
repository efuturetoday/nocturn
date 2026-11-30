package agentkit_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
)

func TestParseSchema_RoundTripSupportedSubset(t *testing.T) {
	raw := json.RawMessage(`{
		"type": "object",
		"description": "a thing",
		"minProperties": 2,
		"properties": {
			"name": {"type": "string", "enum": ["a", "b"]},
			"tags": {"type": "array", "items": {"type": "string"}},
			"to": {"type": "array", "items": {"type": "string", "format": "email"}},
			"body": {"type": "string", "format": "markdown"}
		},
		"required": ["name"]
	}`)
	s, err := agentkit.ParseSchema(raw)
	if err != nil {
		t.Fatalf("ParseSchema: %v", err)
	}
	if s.Type != agentkit.TypeObject || s.Description != "a thing" {
		t.Fatalf("type/description = %q/%q", s.Type, s.Description)
	}
	if len(s.Required) != 1 || s.Required[0] != "name" {
		t.Fatalf("required = %v, want [name]", s.Required)
	}
	name := s.Properties["name"]
	if name == nil || name.Type != agentkit.TypeString || len(name.Enum) != 2 {
		t.Fatalf("name property = %+v", name)
	}
	tags := s.Properties["tags"]
	if tags == nil || tags.Type != agentkit.TypeArray || tags.Items == nil || tags.Items.Type != agentkit.TypeString {
		t.Fatalf("tags property = %+v", tags)
	}
	if to := s.Properties["to"]; to == nil || to.Items == nil || to.Items.Format != agentkit.FormatEmail {
		t.Fatalf("to property = %+v, want items of format email", to)
	}
	if body := s.Properties["body"]; body == nil || body.Format != agentkit.FormatMarkdown {
		t.Fatalf("body property = %+v, want format markdown", body)
	}
	// Unsupported keyword (minProperties) is simply not represented — allowlist by construction.
}

func TestParseSchema_EmptyYieldsNil(t *testing.T) {
	s, err := agentkit.ParseSchema(nil)
	if err != nil || s != nil {
		t.Fatalf("ParseSchema(nil) = (%v, %v), want (nil, nil)", s, err)
	}
}

func TestParseSchema_MalformedError(t *testing.T) {
	if _, err := agentkit.ParseSchema(json.RawMessage(`{bad`)); err == nil {
		t.Fatal("ParseSchema of malformed JSON: err = nil, want error")
	}
}

func TestObject_Prop_Require_Chaining(t *testing.T) {
	s := agentkit.Object(
		agentkit.Prop("a", agentkit.String("d1")),
		agentkit.Prop("b", agentkit.Number("d2")),
	).Require("a")
	if s.Type != agentkit.TypeObject {
		t.Fatalf("type = %q", s.Type)
	}
	if len(s.Properties) != 2 || s.Properties["a"] == nil || s.Properties["b"] == nil {
		t.Fatalf("properties = %+v", s.Properties)
	}
	if len(s.Required) != 1 || s.Required[0] != "a" {
		t.Fatalf("required = %v, want [a]", s.Required)
	}
}

func TestString_WithEnum(t *testing.T) {
	s := agentkit.String("choose").WithEnum("x", "y", "z")
	if s.Type != agentkit.TypeString || len(s.Enum) != 3 || s.Enum[0] != "x" {
		t.Fatalf("enum schema = %+v", s)
	}
}

// Render keeps the portable subset and writes every type name, nested ones included, through the
// provider's casing.
func TestSchemaRender(t *testing.T) {
	s := agentkit.Object(
		agentkit.Prop("q", agentkit.String("query").WithEnum("a", "b")),
		agentkit.Prop("tags", agentkit.Array(agentkit.String("tag"), "tags")),
		agentkit.Prop("to", agentkit.Array(agentkit.String("address").WithFormat(agentkit.FormatEmail), "to")),
		agentkit.Prop("body", agentkit.String("text").WithFormat(agentkit.FormatMarkdown)),
	).Require("q")
	upper := func(t agentkit.SchemaType) string { return strings.ToUpper(string(t)) }

	got := s.Render(upper)
	if got["type"] != "OBJECT" || !reflect.DeepEqual(got["required"], []string{"q"}) {
		t.Fatalf("top = %#v", got)
	}
	props := got["properties"].(map[string]any)
	q := props["q"].(map[string]any)
	if q["type"] != "STRING" || q["description"] != "query" || !reflect.DeepEqual(q["enum"], []string{"a", "b"}) {
		t.Errorf("q = %#v", q)
	}
	items := props["tags"].(map[string]any)["items"].(map[string]any)
	if items["type"] != "STRING" {
		t.Errorf("nested item type = %#v, want STRING", items["type"])
	}
	if _, ok := items["format"]; ok {
		t.Errorf("a string without a format rendered one: %#v", items)
	}
	to := props["to"].(map[string]any)["items"].(map[string]any)
	if to["format"] != "email" {
		t.Errorf("to's items = %#v, want format email", to)
	}
	if body := props["body"].(map[string]any); body["format"] != "markdown" {
		t.Errorf("body = %#v, want format markdown", body)
	}

	var none *agentkit.Schema
	if got := none.Render(func(t agentkit.SchemaType) string { return string(t) }); got["type"] != "object" {
		t.Errorf("nil schema = %#v, want a bare object", got)
	}
}
