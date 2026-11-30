package widget

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"github.com/efuturetoday/nocturn/internal/permtree"
)

// The three actions on work items (ADR-32), through the Items port: create the item the watch then
// follows, update its status and fields, add a line to its history.

var itemType = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

type createItemConfig struct {
	Type   string `json:"type"`
	Title  text   `json:"title"`
	Body   text   `json:"body,omitempty"`
	Status text   `json:"status,omitempty"`
}

type createItem struct{ c createItemConfig }

func newCreateItem(c createItemConfig) (Action, error) {
	if !itemType.MatchString(c.Type) {
		return nil, fmt.Errorf("type %q (want %s)", c.Type, itemType)
	}
	return createItem{c}, nil
}

func (a createItem) Validate(m Mapping) error {
	return errors.Join(a.c.Title.check(m, "create_item title", true), a.c.Body.check(m, "create_item body", false),
		a.c.Status.check(m, "create_item status", false))
}

// Run creates the item and makes it the watch's, when the watch has none yet; a watch that already
// follows an item does not make another one on every run.
func (a createItem) Run(ctx context.Context, env ActionEnv, o Observation) error {
	if env.Item != "" {
		return nil
	}
	id, err := env.Items.Create(ctx, NewItem{Type: a.c.Type, Title: a.c.Title.fill(o.Values),
		Body: a.c.Body.fill(o.Values), Status: a.c.Status.fill(o.Values), By: string(permtree.Watch(env.Watch))})
	if err != nil {
		return err
	}
	if env.Link != nil {
		env.Link(id)
	}
	return nil
}

type updateItemConfig struct {
	Status text            `json:"status,omitempty"`
	Fields map[string]text `json:"fields,omitempty"`
}

type updateItem struct{ c updateItemConfig }

func newUpdateItem(c updateItemConfig) (Action, error) {
	if c.Status == "" && len(c.Fields) == 0 {
		return nil, errors.New("update_item changes a status or fields")
	}
	if len(c.Fields) > maxFields {
		return nil, fmt.Errorf("at most %d fields", maxFields)
	}
	for k := range c.Fields {
		if !nameRe.MatchString(k) {
			return nil, fmt.Errorf("field %q (want %s)", k, nameRe)
		}
	}
	return updateItem{c}, nil
}

func (a updateItem) Validate(m Mapping) error {
	errs := []error{a.c.Status.check(m, "update_item status", false)}
	for k, t := range a.c.Fields {
		errs = append(errs, t.check(m, "update_item field "+k, false))
	}
	return errors.Join(errs...)
}

func (a updateItem) Run(ctx context.Context, env ActionEnv, o Observation) error {
	if env.Item == "" {
		return errors.New("the watch follows no item")
	}
	u := ItemUpdate{Status: a.c.Status.fill(o.Values), By: string(permtree.Watch(env.Watch))}
	if len(a.c.Fields) > 0 {
		u.Fields = map[string]string{}
		for k, t := range a.c.Fields {
			u.Fields[k] = t.fill(o.Values)
		}
	}
	return env.Items.Update(ctx, env.Item, u)
}

type appendHistoryConfig struct {
	Line text `json:"line"`
}

type appendHistory struct{ c appendHistoryConfig }

func newAppendHistory(c appendHistoryConfig) (Action, error) { return appendHistory{c}, nil }

func (a appendHistory) Validate(m Mapping) error {
	return a.c.Line.check(m, "append_history line", true)
}

func (a appendHistory) Run(ctx context.Context, env ActionEnv, o Observation) error {
	if env.Item == "" {
		return errors.New("the watch follows no item")
	}
	return env.Items.Append(ctx, env.Item, string(permtree.Watch(env.Watch)), a.c.Line.fill(o.Values))
}
