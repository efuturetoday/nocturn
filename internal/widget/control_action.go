package widget

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// action is a key that calls a tool: "refresh the parcel's status", "open the garage". The call is
// the widget's, decided in its column of the permission tree for a person who pressed it, so an Ask
// there is asked of them.
type actionKeyConfig struct {
	Label  string `json:"label"`
	Source Source `json:"source"`
	// Confirm is asked on the device before the call is sent; Destructive draws the key as one.
	Confirm     string `json:"confirm,omitempty"`
	Destructive bool   `json:"destructive,omitempty"`
}

// ActionModel is what an action key shows.
type ActionModel struct {
	Label       string `json:"label"`
	Confirm     string `json:"confirm,omitempty"`
	Destructive bool   `json:"destructive,omitempty"`
}

// ActionResult is what pressing an action key answers: the tool's answer, cut to a line.
type ActionResult struct {
	Answer string `json:"answer"`
}

type actionKey struct{ c actionKeyConfig }

func newActionKey(c actionKeyConfig) (Control, error) {
	if c.Label == "" || len(c.Label) > 40 || len(c.Confirm) > 200 {
		return nil, errors.New("an action key needs a label of at most 40 bytes, and a confirmation of at most 200")
	}
	if err := c.Source.validate(); err != nil {
		return nil, err
	}
	return actionKey{c}, nil
}

var _ toolNamer = actionKey{}

// renamed is the key's configuration with its call's tool named by rename (a template's key names
// its plugin's tool as plugin.json does).
func (a actionKey) renamed(rename func(string) string) (json.RawMessage, error) {
	c := a.c
	c.Source.Tool = rename(c.Source.Tool)
	return json.Marshal(c)
}

func (a actionKey) Choices(Env) map[string][]string { return nil }

func (a actionKey) Calls() []Source { return []Source{a.c.Source} }

func (a actionKey) Model(Env, map[string]string) any {
	return ActionModel{Label: a.c.Label, Confirm: a.c.Confirm, Destructive: a.c.Destructive}
}

func (a actionKey) Use(ctx context.Context, u Use, _ json.RawMessage) (any, error) {
	out, err := u.Call(ctx, a.c.Source)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", a.c.Label, err)
	}
	return ActionResult{Answer: textOf(clean(truncateText(out, 200)))}, nil
}

func truncateText(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
