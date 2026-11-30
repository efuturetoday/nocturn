package widget

import (
	"errors"
	"fmt"
)

// list is rows out of a list value: departures, stations, a parcel's stops.
type listConfig struct {
	// Items is a mapped "each" value; the rest name fields of its records.
	Items    string `json:"items"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	Trailing string `json:"trailing,omitempty"`
	Badge    string `json:"badge,omitempty"`
	// Max caps the rows shown (default 5, at most 50).
	Max int `json:"max,omitempty"`
}

// ListModel is what a list view draws.
type ListModel struct {
	Items []ListItem `json:"items"`
	// More is how many rows the answer had beyond those shown.
	More int `json:"more,omitempty"`
}

// ListItem is one row.
type ListItem struct {
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	Trailing string `json:"trailing,omitempty"`
	Badge    string `json:"badge,omitempty"`
}

type list struct{ c listConfig }

func newList(c listConfig) (View, error) {
	if c.Max < 0 || c.Max > maxEach {
		return nil, fmt.Errorf("max must be 1 to %d", maxEach)
	}
	if c.Max == 0 {
		c.Max = 5
	}
	return list{c}, nil
}

func (l list) Validate(m Mapping) error {
	if err := needsValue(m, "list", l.c.Items); err != nil {
		return err
	}
	if m[l.c.Items].Each == "" {
		return fmt.Errorf("list: %q is not an each value", l.c.Items)
	}
	if l.c.Title == "" {
		return errors.New("list: no title field named")
	}
	return errors.Join(
		needsField(m, l.c.Items, "list title", l.c.Title),
		needsField(m, l.c.Items, "list subtitle", l.c.Subtitle),
		needsField(m, l.c.Items, "list trailing", l.c.Trailing),
		needsField(m, l.c.Items, "list badge", l.c.Badge),
	)
}

func (l list) Render(f Frame) (any, error) {
	out := ListModel{Items: []ListItem{}}
	rows := records(f.Values[l.c.Items])
	for i, r := range rows {
		if i == l.c.Max {
			out.More = len(rows) - i
			break
		}
		out.Items = append(out.Items, ListItem{
			Title:    textOf(r[l.c.Title]),
			Subtitle: field(r, l.c.Subtitle),
			Trailing: field(r, l.c.Trailing),
			Badge:    field(r, l.c.Badge),
		})
	}
	return out, nil
}

// records is a list value's records.
func records(v any) []map[string]any {
	var out []map[string]any
	for _, e := range listOf(v) {
		if r, ok := e.(map[string]any); ok {
			out = append(out, r)
		}
	}
	return out
}

func field(r map[string]any, name string) string {
	if name == "" {
		return ""
	}
	return textOf(r[name])
}

// scalar is a value as one value: the first of a list, nothing of a record.
func scalar(v any) any {
	switch t := v.(type) {
	case []any:
		if len(t) == 0 {
			return nil
		}
		return scalar(t[0])
	case map[string]any:
		return nil
	}
	return v
}
