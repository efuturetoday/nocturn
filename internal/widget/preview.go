package widget

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Preview is a template's widget drawn from its demo answer (Template.Demo): the view's kind and its
// model, exactly what a widget of it would send after a run that got that answer. The Library draws
// it before anything is installed; no tool is called for it.
type Preview struct {
	View  string `json:"view"`
	Model any    `json:"model" tstype:"unknown"`
}

// Preview draws the template's widget from its demo answer through its own mapping and view, at now
// in loc; nil when it brings no demo. A demo that does not give every value the mapping reads, or
// that the view cannot draw, is an error: a preview of something the widget never shows would sell
// what it does not do.
func (t Template) Preview(k *Kinds, now time.Time, loc *time.Location) (*Preview, error) {
	if len(t.Demo) == 0 {
		return nil, nil
	}
	answer, err := ParseAnswer(string(t.Demo))
	if err != nil {
		return nil, fmt.Errorf("demo: %w", err)
	}
	values, err := t.Map.Apply(answer, loc)
	if err != nil {
		return nil, fmt.Errorf("demo: %w", err)
	}
	var missing []string
	for _, name := range t.Map.Names() {
		if v, ok := values[name]; !ok || v == nil || (t.Map[name].Each != "" && len(listOf(v)) == 0) {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("demo: gives nothing for %v", missing)
	}
	view, err := k.Views.Build(t.View)
	if err != nil {
		return nil, err
	}
	model, err := view.Render(Frame{Values: values, Now: now, Loc: loc})
	if err != nil {
		return nil, fmt.Errorf("demo: %w", err)
	}
	return &Preview{View: t.View.Kind, Model: model}, nil
}

// validDemo checks a demo answer as a preview would read it: a JSON value no larger than an answer,
// that draws.
func (t Template) validDemo(k *Kinds) error {
	if len(t.Demo) == 0 {
		return nil
	}
	if !json.Valid(t.Demo) {
		return errors.New("demo: not JSON")
	}
	_, err := t.Preview(k, time.Now(), time.UTC)
	return err
}
