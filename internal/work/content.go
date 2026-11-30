package work

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Content is what an item says: the part a revision keeps and a restore puts back. Its workflow — the
// status, the assignee, a parked call, the conversations it links to — is no part of it.
type Content struct {
	Title       string          `json:"title"`
	Type        string          `json:"type"`
	Data        json.RawMessage `json:"data,omitempty"`
	Body        string          `json:"body,omitempty"`
	Collection  string          `json:"collection,omitempty"`
	Place       string          `json:"place,omitempty"`
	RemindAt    time.Time       `json:"remindAt,omitzero"`
	Attachments []Attachment    `json:"attachments,omitempty"`
}

// Content is the item's content now.
func (it Item) Content() Content {
	return Content{
		Title: it.Title, Type: it.Type, Data: it.Data, Body: it.Body, Collection: it.Collection,
		Place: it.Place, RemindAt: it.When(), Attachments: slices.Clone(it.Attachments),
	}
}

// SetContent gives the item c; its workflow and the reminder's popped and read state stay.
func (it *Item) SetContent(c Content) {
	it.Title, it.Type, it.Data, it.Body = c.Title, c.Type, c.Data, c.Body
	it.Collection, it.Place, it.Attachments = c.Collection, c.Place, slices.Clone(c.Attachments)
	it.SetWhen(c.RemindAt)
}

// fieldData is the key of the item's data as a whole; one field of it is fieldData + "/<name>".
const fieldData = "data"

// contentField is one field of Content: its key (what Changed names), its label where no layout gives
// one, and its value. A new field of Content is a line here, and every diff, summary and tool
// description that lists the fields has it.
type contentField struct {
	key, label string
	value      func(Content) any
}

var contentFields = []contentField{
	{"title", "Title", func(c Content) any { return c.Title }},
	{"type", "Type", func(c Content) any { return c.Type }},
	{fieldData, "Data", func(c Content) any { return c.Data }},
	{"body", "Body", func(c Content) any { return c.Body }},
	{"collection", "Collection", func(c Content) any { return c.Collection }},
	{"place", "Place", func(c Content) any { return c.Place }},
	{"remind", "Time", func(c Content) any {
		if c.RemindAt.IsZero() {
			return nil
		}
		return c.RemindAt
	}},
	{"attachments", "Attachments", func(c Content) any { return c.Attachments }},
}

// ContentKeys is the keys of the content's fields, in order: what a revision keeps.
func ContentKeys() []string {
	out := make([]string, 0, len(contentFields))
	for _, f := range contentFields {
		out = append(out, f.key)
	}
	return out
}

// Changed is the keys of the fields that differ between a and b, in the order of ContentKeys. Data that
// is an object on both sides is compared field by field ("data/ingredients"); otherwise it is one
// field, "data". Values are compared as JSON, so a different spacing or key order is no change.
func Changed(a, b Content) []string {
	var out []string
	for _, f := range contentFields {
		if f.key == fieldData {
			out = append(out, changedData(a.Data, b.Data)...)
			continue
		}
		if !sameJSON(encode(f.value(a)), encode(f.value(b))) {
			out = append(out, f.key)
		}
	}
	return out
}

// changedData is the data's fields that differ, each "data/<name>", sorted; "data" when either side is
// not an object.
func changedData(a, b json.RawMessage) []string {
	ma, okA := object(a)
	mb, okB := object(b)
	// No data beside an object is an object with no fields: what it gained are its changes.
	okA, okB = okA || (isNull(a) && okB), okB || (isNull(b) && okA)
	if !okA || !okB {
		if sameJSON(a, b) {
			return nil
		}
		return []string{fieldData}
	}
	keys := map[string]bool{}
	for k := range ma {
		keys[k] = true
	}
	for k := range mb {
		keys[k] = true
	}
	var out []string
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		if !sameJSON(ma[k], mb[k]) {
			out = append(out, fieldData+"/"+k)
		}
	}
	return out
}

// Value is the value of the field key (a key Changed names) in c, as JSON; nil when it has none.
func (c Content) Value(key string) json.RawMessage {
	if name, ok := strings.CutPrefix(key, fieldData+"/"); ok {
		m, _ := object(c.Data)
		return m[name]
	}
	for _, f := range contentFields {
		if f.key == key {
			return encode(f.value(c))
		}
	}
	return nil
}

// FieldLabel is what a surface calls the field key of an item of type t: the first label a block of its
// layout that shows the field gives it (BlockKind.Shows), else the field's own word ("totalTime" reads
// "Total time").
func (t Type) FieldLabel(key string) string {
	for _, b := range t.Layout {
		k, ok := BlockKindOf(b.Block)
		if !ok {
			continue
		}
		for _, s := range k.Shows(b) {
			if s.Key == key && s.Label != "" {
				return s.Label
			}
		}
	}
	if name, ok := strings.CutPrefix(key, fieldData+"/"); ok {
		return words(name)
	}
	for _, f := range contentFields {
		if f.key == key {
			return f.label
		}
	}
	return key
}

// words is a field's name as words: "totalTime" and "total_time" read "Total time".
func words(name string) string {
	var b strings.Builder
	for i, r := range name {
		switch {
		case r == '_' || r == '-':
			b.WriteRune(' ')
		case i > 0 && unicode.IsUpper(r):
			b.WriteRune(' ')
			b.WriteRune(unicode.ToLower(r))
		case i == 0:
			b.WriteRune(unicode.ToUpper(r))
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// object is raw as an object's fields, and whether it is one.
func object(raw json.RawMessage) (map[string]json.RawMessage, bool) {
	if isNull(raw) {
		return nil, false
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil || m == nil {
		return nil, false
	}
	return m, true
}

// encode is v as JSON; nil for nothing (an empty string, list or data).
func encode(v any) json.RawMessage {
	switch x := v.(type) {
	case nil:
		return nil
	case string:
		if x == "" {
			return nil
		}
	case json.RawMessage:
		if isNull(x) {
			return nil
		}
		return x
	case []Attachment:
		if len(x) == 0 {
			return nil
		}
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}

// sameJSON reports whether a and b are the same JSON value: nothing and null are the same, spacing
// and the order of an object's keys are not a difference.
func sameJSON(a, b json.RawMessage) bool {
	if isNull(a) || isNull(b) {
		return isNull(a) && isNull(b)
	}
	return bytes.Equal(canonical(a), canonical(b))
}

func canonical(raw json.RawMessage) []byte {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return raw
	}
	b, err := json.Marshal(v)
	if err != nil {
		return raw
	}
	return b
}

func isNull(raw json.RawMessage) bool {
	s := bytes.TrimSpace(raw)
	return len(s) == 0 || string(s) == "null"
}
