package widget

import (
	"errors"
	"fmt"
	"strings"
)

// status is one state shown as a level: a parcel's state, a service up or down.
type statusConfig struct {
	// State is the mapped value whose text decides the level, through States (exact, case folded).
	State string `json:"state"`
	// States maps a state's text to a level; Otherwise is the level of any other text.
	States    map[string]StatusLevel `json:"states,omitempty"`
	Otherwise StatusLevel            `json:"otherwise,omitempty"`
	// Label names a mapped value shown as the headline (the state itself when empty); Detail one
	// shown under it.
	Label  string `json:"label,omitempty"`
	Detail string `json:"detail,omitempty"`
	// Glyph and Ambient, a glyph beside the state and an ambience behind it (decor.go).
	decorConfig
}

// StatusLevel is how a state reads at a glance.
type StatusLevel string

// The levels of a status.
const (
	LevelOK      StatusLevel = "ok"
	LevelInfo    StatusLevel = "info"
	LevelWarn    StatusLevel = "warn"
	LevelError   StatusLevel = "error"
	LevelUnknown StatusLevel = "unknown"
)

func (l StatusLevel) valid() bool {
	switch l {
	case LevelOK, LevelInfo, LevelWarn, LevelError, LevelUnknown:
		return true
	}
	return false
}

// StatusModel is what a status view draws.
type StatusModel struct {
	Level  StatusLevel `json:"level"`
	State  string      `json:"state"`
	Label  string      `json:"label,omitempty"`
	Detail string      `json:"detail,omitempty"`
	Decor  `tstype:",extends"`
}

type status struct{ c statusConfig }

func newStatus(c statusConfig) (View, error) {
	if c.Otherwise == "" {
		c.Otherwise = LevelUnknown
	}
	if !c.Otherwise.valid() {
		return nil, fmt.Errorf("level %q (want ok, info, warn, error or unknown)", c.Otherwise)
	}
	states := make(map[string]StatusLevel, len(c.States))
	for k, l := range c.States {
		if !l.valid() {
			return nil, fmt.Errorf("state %q: level %q (want ok, info, warn, error or unknown)", k, l)
		}
		states[strings.ToLower(k)] = l
	}
	if len(states) > 32 {
		return nil, errors.New("more than 32 states")
	}
	c.States = states
	return status{c}, nil
}

func (s status) Validate(m Mapping) error {
	errs := []error{needsValue(m, "status", s.c.State)}
	if s.c.Label != "" {
		errs = append(errs, needsValue(m, "status label", s.c.Label))
	}
	if s.c.Detail != "" {
		errs = append(errs, needsValue(m, "status detail", s.c.Detail))
	}
	errs = append(errs, s.c.decorConfig.validate(m))
	return errors.Join(errs...)
}

func (s status) Render(f Frame) (any, error) {
	state := textOf(scalar(f.Values[s.c.State]))
	level, ok := s.c.States[strings.ToLower(state)]
	if !ok {
		level = s.c.Otherwise
	}
	out := StatusModel{Level: level, State: state, Label: state, Decor: s.c.render(f.Values)}
	if s.c.Label != "" {
		out.Label = textOf(scalar(f.Values[s.c.Label]))
	}
	if s.c.Detail != "" {
		out.Detail = textOf(scalar(f.Values[s.c.Detail]))
	}
	return out, nil
}
