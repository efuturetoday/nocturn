package widget

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// The two controls that set a parameter: a segment (a few options side by side: hours or days, E5 or
// diesel) and a picker (a longer list, or the household's places).

// Option is one value a person may choose, with what it is called.
type Option struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type segmentConfig struct {
	Param   string   `json:"param"`
	Label   string   `json:"label,omitempty"`
	Options []Option `json:"options"`
}

type pickerConfig struct {
	Param   string   `json:"param"`
	Label   string   `json:"label,omitempty"`
	Options []Option `json:"options,omitempty"`
	// Places offers the household's named places (the profile's), by name, instead of Options.
	Places bool `json:"places,omitempty"`
}

// ChoiceModel is what a segment and a picker show: the options and the one chosen.
type ChoiceModel struct {
	Param    string   `json:"param"`
	Label    string   `json:"label,omitempty"`
	Options  []Option `json:"options"`
	Selected string   `json:"selected"`
}

// ChoiceInput is what a surface sends when a person chooses.
type ChoiceInput struct {
	Value string `json:"value"`
}

const maxOptions = 24

// choice is a control that sets one parameter to one of its options.
type choice struct {
	param, label string
	options      []Option
	places       bool
}

func newSegment(c segmentConfig) (Control, error) {
	if len(c.Options) < 2 || len(c.Options) > 5 {
		return nil, errors.New("a segment has 2 to 5 options")
	}
	return newChoice(c.Param, c.Label, c.Options, false)
}

func newPicker(c pickerConfig) (Control, error) {
	switch {
	case c.Places && len(c.Options) > 0:
		return nil, errors.New("a picker offers places or options, not both")
	case !c.Places && len(c.Options) == 0:
		return nil, errors.New("a picker needs options, or places")
	}
	return newChoice(c.Param, c.Label, c.Options, c.Places)
}

func newChoice(param, label string, options []Option, places bool) (Control, error) {
	if !nameRe.MatchString(param) {
		return nil, fmt.Errorf("param %q (want %s)", param, nameRe)
	}
	if len(options) > maxOptions || len(label) > 80 {
		return nil, fmt.Errorf("at most %d options and a label of 80 bytes", maxOptions)
	}
	seen := map[string]bool{}
	for _, o := range options {
		if o.Value == "" || seen[o.Value] || len(o.Value) > 256 || len(o.Label) > 80 ||
			strings.ContainsFunc(o.Value+o.Label, isControl) {
			return nil, fmt.Errorf("option %q: a value given once, of one line", o.Value)
		}
		seen[o.Value] = true
	}
	return choice{param: param, label: label, options: options, places: places}, nil
}

func (c choice) offered(env Env) []Option {
	if !c.places {
		return c.options
	}
	out := make([]Option, 0, len(env.Places))
	for _, p := range env.Places {
		out = append(out, Option{Label: p, Value: p})
	}
	return out
}

func (c choice) Choices(env Env) map[string][]string {
	var values []string
	for _, o := range c.offered(env) {
		values = append(values, o.Value)
	}
	return map[string][]string{c.param: values}
}

func (c choice) Calls() []Source { return nil }

var _ placeOffer = choice{}

// placesParam names the parameter it sets when it offers the household's places.
func (c choice) placesParam() (string, bool) { return c.param, c.places }

func (c choice) Model(env Env, params map[string]string) any {
	return ChoiceModel{Param: c.param, Label: c.label, Options: c.offered(env), Selected: params[c.param]}
}

func (c choice) Use(_ context.Context, u Use, input json.RawMessage) (any, error) {
	var in ChoiceInput
	if err := strict(input, &in); err != nil {
		return nil, fmt.Errorf("want {\"value\": …}: %w", err)
	}
	if !slices.ContainsFunc(c.offered(u.Env()), func(o Option) bool { return o.Value == in.Value }) {
		return nil, fmt.Errorf("%q is not one of the options", in.Value)
	}
	return nil, u.SetParam(c.param, in.Value)
}
