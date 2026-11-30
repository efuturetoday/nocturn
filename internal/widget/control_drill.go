package widget

import (
	"context"
	"encoding/json"
	"errors"
)

// drill opens a detail: the same values drawn as another view (every departure instead of three, the
// price as a chart over the day). It calls nothing.
type drillConfig struct {
	Label string  `json:"label"`
	View  Variant `json:"view"`
}

// DrillModel is what a drill-in shows before it is used.
type DrillModel struct {
	Label string `json:"label"`
}

// Detail is what using a drill-in answers: the detail's view, rendered.
type Detail struct {
	Kind  string `json:"kind"`
	Model any    `json:"model" tstype:"unknown"`
}

type drill struct{ c drillConfig }

// nester is a control that draws a view of its own; a widget's build validates that view against
// the mapping as it does the widget's own.
type nester interface {
	views() []Variant
}

func newDrill(c drillConfig) (Control, error) {
	if c.Label == "" || len(c.Label) > 80 {
		return nil, errors.New("a drill-in needs a label of at most 80 bytes")
	}
	if c.View.Kind == "" {
		return nil, errors.New("a drill-in needs a view")
	}
	return drill{c}, nil
}

func (d drill) views() []Variant { return []Variant{d.c.View} }

func (d drill) Choices(Env) map[string][]string { return nil }

func (d drill) Calls() []Source { return nil }

func (d drill) Model(Env, map[string]string) any { return DrillModel{Label: d.c.Label} }

func (d drill) Use(_ context.Context, u Use, _ json.RawMessage) (any, error) {
	m, err := u.Render(d.c.View)
	if err != nil {
		return nil, err
	}
	return Detail{Kind: d.c.View.Kind, Model: m}, nil
}
