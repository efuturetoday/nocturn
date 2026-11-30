package widget

import (
	"errors"
	"math"
	"time"
)

// countdown is the time left until a moment the answer names: the next train, a parcel's window.
type countdownConfig struct {
	// At is a mapped value holding a time (RFC 3339 text or Unix seconds).
	At    string `json:"at"`
	Label string `json:"label,omitempty"`
	// Caption names a mapped value shown under it.
	Caption string `json:"caption,omitempty"`
	// Glyph and Ambient, a glyph beside the time and an ambience behind it (decor.go).
	decorConfig
}

// CountdownModel is what a countdown view draws. A surface counts down from At itself; Seconds is
// how far away it was when the model was made.
type CountdownModel struct {
	At      string  `json:"at,omitempty"`
	Seconds float64 `json:"seconds"`
	Label   string  `json:"label,omitempty"`
	Caption string  `json:"caption,omitempty"`
	Decor   `tstype:",extends"`
}

type countdown struct{ c countdownConfig }

func newCountdown(c countdownConfig) (View, error) {
	if len(c.Label) > 80 {
		return nil, errors.New("label too long")
	}
	return countdown{c}, nil
}

func (c countdown) Validate(m Mapping) error {
	if err := needsValue(m, "countdown", c.c.At); err != nil {
		return err
	}
	if c.c.Caption != "" {
		if err := needsValue(m, "countdown caption", c.c.Caption); err != nil {
			return err
		}
	}
	return c.c.decorConfig.validate(m)
}

func (c countdown) Render(f Frame) (any, error) {
	out := CountdownModel{Label: c.c.Label, Decor: c.c.render(f.Values)}
	if c.c.Caption != "" {
		out.Caption = textOf(scalar(f.Values[c.c.Caption]))
	}
	if at, ok := timeOf(scalar(f.Values[c.c.At])); ok {
		out.At = at.UTC().Format(time.RFC3339)
		out.Seconds = math.Round(at.Sub(f.Now).Seconds())
	}
	return out, nil
}
