package view

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/efuturetoday/nocturn/internal/work"
)

// An item's revisions as a surface shows them: who changed what, each version laid out by the type as
// the item itself is, and the fields it changed, old beside new, as text. Nothing here knows a type
// by name: the fields are the content's and the data's, their labels the type's layout.

// WorkRevision is one version of an item's content.
type WorkRevision struct {
	Rev int       `json:"rev"`
	At  time.Time `json:"at"`
	// By is the holder that wrote it ("owner", "chat:<id>", "agent:<name>"); ByLabel who that is in
	// words ("You", the agent's name, "Assistant").
	By      string `json:"by,omitempty"`
	ByLabel string `json:"byLabel"`
	Note    string `json:"note,omitempty"`
	// Summary names what it changed ("Title, Ingredients"), "Made" for the item as made.
	Summary string `json:"summary"`
	// Current says it is what the item says now: there is nothing to restore.
	Current bool `json:"current,omitempty"`
	// Changes are the fields it changed, before and after; empty for the first and where the revision
	// before it is no longer kept.
	Changes []WorkFieldChange `json:"changes"`
	// Item is the item with this revision's content, to lay out by its type as the item is.
	Item WorkItem `json:"item"`
}

// WorkFieldChange is one field a revision changed, its value before and after as text.
type WorkFieldChange struct {
	// Field is the content's key: "title", "body", "data/ingredients" …
	Field string `json:"field"`
	Label string `json:"label"`
	Old   string `json:"old"`
	New   string `json:"new"`
}

// summaryFields is how many changed fields a summary names before it counts the rest.
const summaryFields = 3

// WorkRevisionsOf is item id's revisions in s, newest first.
func WorkRevisionsOf(s *work.Store, id string) ([]WorkRevision, error) {
	it, ok := s.Get(id)
	if !ok {
		return nil, work.ErrNotFound
	}
	revs, err := s.Revisions(id)
	if err != nil {
		return nil, err
	}
	now := it.Content()
	names := map[string]string{}
	for _, c := range s.Collections() {
		names[c.ID] = c.Name
	}
	out := make([]WorkRevision, 0, len(revs))
	for i, r := range slices.Backward(revs) {
		t, _ := s.Types().Type(r.Content.Type)
		v := WorkRevision{
			Rev: r.Rev, At: r.At, By: r.By, ByLabel: byLabel(r.By), Note: r.Note,
			Summary: revisionSummary(t, r.Changed), Current: len(work.Changed(now, r.Content)) == 0,
			Changes: []WorkFieldChange{},
		}
		if i > 0 {
			before := revs[i-1].Content
			for _, key := range r.Changed {
				v.Changes = append(v.Changes, WorkFieldChange{
					Field: key, Label: t.FieldLabel(key),
					Old: fieldText(key, before, names, s.Types()), New: fieldText(key, r.Content, names, s.Types()),
				})
			}
		}
		then := it
		then.SetContent(r.Content)
		v.Item = WorkItemOf(then)
		v.Item.History = []WorkChange{}
		out = append(out, v)
	}
	return out, nil
}

// revisionSummary names the fields changed by their labels, the first few and how many more.
func revisionSummary(t work.Type, changed []string) string {
	if len(changed) == 0 {
		return "Made"
	}
	labels := make([]string, 0, len(changed))
	for _, k := range changed {
		if l := t.FieldLabel(k); !slices.Contains(labels, l) {
			labels = append(labels, l)
		}
	}
	if len(labels) > summaryFields {
		return fmt.Sprintf("%s +%d", strings.Join(labels[:summaryFields], ", "), len(labels)-summaryFields)
	}
	return strings.Join(labels, ", ")
}

// byLabel is a holder in words: the owner is "You", an agent its name, a chat or a spoken session the
// assistant.
func byLabel(by string) string {
	switch {
	case by == "" || by == work.Owner:
		return "You"
	case strings.HasPrefix(by, "agent:"):
		return strings.TrimPrefix(by, "agent:")
	case by == "chat" || strings.HasPrefix(by, "chat:") || by == "voice":
		return "Assistant"
	}
	return by
}

// fieldText is the field key of c as text. The content's own fields read as what they name (a
// collection's name, a type's label, a time, the files); a field of the data reads as JSON does,
// whatever the type: a string as itself, a list a line per entry, an object its values.
func fieldText(key string, c work.Content, collections map[string]string, types work.Types) string {
	switch key {
	case "collection":
		if c.Collection == "" {
			return ""
		}
		if n, ok := collections[c.Collection]; ok {
			return n
		}
		return c.Collection
	case "type":
		if t, ok := types.Type(c.Type); ok && t.Label != "" {
			return t.Label
		}
		return c.Type
	case "remind":
		if c.RemindAt.IsZero() {
			return ""
		}
		return c.RemindAt.Local().Format("Mon 2 Jan 2006 15:04")
	case "attachments":
		lines := make([]string, 0, len(c.Attachments))
		for _, a := range c.Attachments {
			name := a.Name
			if name == "" {
				name = a.Ref[:min(len(a.Ref), 12)]
			}
			lines = append(lines, name+" ("+a.MIME+")")
		}
		return strings.Join(lines, "\n")
	}
	return jsonText(c.Value(key))
}

// jsonText is a JSON value as text: a string as itself, a number or a true as written, a list a line
// per entry, an object its values joined by " · " in the order of its keys and then the names of its
// true fields ("200 g flour · done").
func jsonText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return string(raw)
	}
	return valueText(v)
}

func valueText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "yes"
		}
		return "no"
	case float64:
		return fmt.Sprint(x)
	case []any:
		lines := make([]string, 0, len(x))
		for _, e := range x {
			lines = append(lines, valueText(e))
		}
		return strings.Join(lines, "\n")
	case map[string]any:
		var parts, flags []string
		for _, k := range slices.Sorted(maps.Keys(x)) {
			switch e := x[k].(type) {
			case bool:
				if e {
					flags = append(flags, k)
				}
			default:
				if s := valueText(e); s != "" {
					parts = append(parts, s)
				}
			}
		}
		return strings.Join(append(parts, flags...), " · ")
	}
	return fmt.Sprint(v)
}
