package agentkit

import (
	"encoding/json"
	"fmt"
)

// SchemaType is a JSON Schema primitive type.
type SchemaType string

const (
	TypeObject  SchemaType = "object"
	TypeString  SchemaType = "string"
	TypeNumber  SchemaType = "number"
	TypeInteger SchemaType = "integer"
	TypeBoolean SchemaType = "boolean"
	TypeArray   SchemaType = "array"
)

// Schema is agentkit's canonical, provider-agnostic parameter schema. It is the ONE representation
// of a tool's arguments: build it with the helpers below, or parse a foreign JSON Schema into it
// with ParseSchema — either way you get a Schema. An adapter renders it to a provider's accepted
// JSON Schema. There is nothing to "sanitize": the model only expresses supported constructs, so
// unsupported keywords simply have no field and never reach a provider (allowlist by construction).
type Schema struct {
	Type        SchemaType
	Description string
	Properties  map[string]*Schema // for Object
	Required    []string           // for Object
	Items       *Schema            // for Array
	Enum        []string           // for String
	// Format names what a value holds beyond its type ("email", "markdown", "date-time" for a
	// string; "attachment" for an object), JSON Schema's own word for it. A model reads it as a hint;
	// a surface that edits the arguments (a draft's editor) reads it to know an address, rich text or
	// a file from any other value.
	Format string
}

// Field is one named property of an Object schema.
type Field struct {
	Name   string
	Schema *Schema
}

// Prop names a property for Object.
func Prop(name string, schema *Schema) Field { return Field{Name: name, Schema: schema} }

// Object builds an object schema from its properties. Chain .Require to mark required ones.
func Object(props ...Field) *Schema {
	s := &Schema{Type: TypeObject, Properties: make(map[string]*Schema, len(props))}
	for _, p := range props {
		s.Properties[p.Name] = p.Schema
	}
	return s
}

// Require marks properties as required and returns the schema (for chaining).
func (s *Schema) Require(names ...string) *Schema {
	s.Required = names
	return s
}

// WithEnum restricts a string schema to a set of values and returns it (for chaining).
func (s *Schema) WithEnum(values ...string) *Schema {
	s.Enum = values
	return s
}

// WithFormat says what a schema holds (FormatEmail, FormatMarkdown, FormatAttachment) and returns
// it (for chaining).
func (s *Schema) WithFormat(format string) *Schema {
	s.Format = format
	return s
}

// The formats a value may have that a surface reads.
const (
	// FormatEmail is the format of a string that is an e-mail address.
	FormatEmail = "email"
	// FormatMarkdown is the format of a string that is Markdown: a surface that edits it offers rich
	// text (bold, italics, lists, links, quotes) and keeps the Markdown.
	FormatMarkdown = "markdown"
	// FormatAttachment is the format of an object that names a file a call sends: {"path"} in the
	// consumer's files, or {"ref"} of a file it keeps by content, with an optional {"name"}. A surface
	// that edits it shows the file and offers to remove it or add another.
	FormatAttachment = "attachment"
)

func String(description string) *Schema  { return &Schema{Type: TypeString, Description: description} }
func Number(description string) *Schema  { return &Schema{Type: TypeNumber, Description: description} }
func Integer(description string) *Schema { return &Schema{Type: TypeInteger, Description: description} }
func Bool(description string) *Schema    { return &Schema{Type: TypeBoolean, Description: description} }

// Array builds an array schema over an item schema.
func Array(items *Schema, description string) *Schema {
	return &Schema{Type: TypeArray, Description: description, Items: items}
}

// ParseSchema maps a foreign JSON Schema into a Schema, keeping the supported constructs (type,
// description, properties, required, items, string enum and format) and dropping the rest by simply not
// representing it — so an MCP/plugin tool's hand-written schema goes through the same render path,
// no blocklist. An empty input yields nil (a no-arg tool). Malformed JSON is an error.
func ParseSchema(raw json.RawMessage) (*Schema, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var node map[string]any
	if err := json.Unmarshal(raw, &node); err != nil {
		return nil, fmt.Errorf("agentkit: parse schema: %w", err)
	}
	return parseNode(node), nil
}

func parseNode(node map[string]any) *Schema {
	s := &Schema{}
	if t, ok := node["type"].(string); ok {
		s.Type = SchemaType(t)
	}
	if d, ok := node["description"].(string); ok {
		s.Description = d
	}
	if props, ok := node["properties"].(map[string]any); ok {
		s.Properties = make(map[string]*Schema, len(props))
		for name, v := range props {
			if pm, ok := v.(map[string]any); ok {
				s.Properties[name] = parseNode(pm)
			}
		}
	}
	if req, ok := node["required"].([]any); ok {
		for _, r := range req {
			if rs, ok := r.(string); ok {
				s.Required = append(s.Required, rs)
			}
		}
	}
	if items, ok := node["items"].(map[string]any); ok {
		s.Items = parseNode(items)
	}
	if enum, ok := node["enum"].([]any); ok {
		for _, e := range enum {
			if es, ok := e.(string); ok {
				s.Enum = append(s.Enum, es)
			}
		}
	}
	if f, ok := node["format"].(string); ok {
		s.Format = f
	}
	return s
}

// Render maps the schema to the JSON-Schema-shaped map an LLM API's tool declaration takes, writing
// each type name with typeName (providers differ: an OpenAI-compatible endpoint wants "object",
// Gemini "OBJECT"). Because Schema only holds the portable subset shared by OpenAI, Anthropic and
// Gemini — type, description, properties, required, items, enum, format (Gemini takes any format and
// acts on few) — there is nothing to strip: the
// output is the safe lowest common denominator by construction. A nil schema renders as an object
// with no properties, since a tool without arguments still needs a parameters block.
func (s *Schema) Render(typeName func(SchemaType) string) map[string]any {
	if s == nil {
		return map[string]any{"type": typeName(TypeObject), "properties": map[string]any{}}
	}
	m := map[string]any{}
	if s.Type != "" {
		m["type"] = typeName(s.Type)
	}
	if s.Description != "" {
		m["description"] = s.Description
	}
	if len(s.Properties) > 0 {
		props := make(map[string]any, len(s.Properties))
		for name, p := range s.Properties {
			props[name] = p.Render(typeName)
		}
		m["properties"] = props
	}
	if len(s.Required) > 0 {
		m["required"] = s.Required
	}
	if s.Items != nil {
		m["items"] = s.Items.Render(typeName)
	}
	if len(s.Enum) > 0 {
		m["enum"] = s.Enum
	}
	if s.Format != "" {
		m["format"] = s.Format
	}
	return m
}
