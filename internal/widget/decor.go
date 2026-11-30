package widget

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// A glance (a stat, a time, a state) may carry more than its figure: a glyph beside it, a small line
// drawing of what it is about (rain, a train), and an ambience behind it, a quiet moving texture
// that plays a few seconds when the value comes and then rests (rain falling, snow). A glyph is a
// Lucide icon, named by its name there; an ambience is one of a fixed set of drawings of the app's own,
// declared here and drawn by its registry (shared/blocks/ambiences.ts). A template names one fixed,
// or lets its mapping choose one from the answer through a lookup whose every word is in the set;
// Template.Validate refuses anything else, so no answer can name a drawing the app has not got.

//go:embed lucide_icons.txt
var lucideIcons string

// lucideNames is every icon of Lucide a glyph may be, by its name or an old name of it, as the
// icon package the app depends on has them (lucide_icons.txt, written by mobile/scripts/lucide-glyphs.mjs
// and held to the package by TestLucideList_IsCurrent).
var lucideNames = func() map[string]struct{} {
	m := map[string]struct{}{}
	for n := range strings.FieldsSeq(lucideIcons) {
		m[n] = struct{}{}
	}
	return m
}()

// Glyph is a small line drawing beside a figure: the name of a Lucide icon ("cloud-rain").
type Glyph string

// IsGlyph reports whether name is an icon of Lucide.
func IsGlyph(name string) bool {
	_, ok := lucideNames[name]
	return ok
}

// Ambient is a texture behind a glance's content.
type Ambient string

// Ambient is one of these.
const (
	AmbientRain    Ambient = "rain"
	AmbientDrizzle Ambient = "drizzle"
	AmbientSnow    Ambient = "snow"
	AmbientStorm   Ambient = "storm"
	AmbientSun     Ambient = "sun"
	AmbientFog     Ambient = "fog"
)

// ambients is the set. A new ambience is a constant, a line here and an entry in the app's registry.
var ambients = []Ambient{AmbientRain, AmbientDrizzle, AmbientSnow, AmbientStorm, AmbientSun, AmbientFog}

// Ambients is every ambience a view may carry.
func Ambients() []Ambient { return slices.Clone(ambients) }

// Decor is what a glance's model carries besides its figure; empty when its template names none.
type Decor struct {
	Glyph   Glyph   `json:"glyph,omitempty"`
	Ambient Ambient `json:"ambient,omitempty"`
}

// decorConfig is what a glance's configuration says of its decor: a glyph and an ambience, each
// fixed or chosen by the mapping.
type decorConfig struct {
	Glyph   decorRef `json:"glyph"`
	Ambient decorRef `json:"ambient"`
}

// decorRef names one of a set: Fixed, a name of it ("train"), or From, a lookup value of the mapping
// ({"from": "sky"}) whose every word is a name of it or "" (none).
type decorRef struct {
	Fixed string
	From  string
}

// UnmarshalJSON reads a name as fixed and {"from": "<value>"} as chosen by the mapping.
func (r *decorRef) UnmarshalJSON(data []byte) error {
	*r = decorRef{}
	if t := bytes.TrimSpace(data); len(t) > 0 && t[0] == '"' {
		return json.Unmarshal(data, &r.Fixed)
	}
	var from struct {
		From string `json:"from"`
	}
	if err := strict(data, &from); err != nil {
		return err
	}
	if from.From == "" {
		return errors.New(`want a name or {"from": "<a value of the map>"}`)
	}
	r.From = from.From
	return nil
}

// MarshalJSON writes it as it is read.
func (r decorRef) MarshalJSON() ([]byte, error) {
	if r.From != "" {
		return json.Marshal(map[string]string{"from": r.From})
	}
	return json.Marshal(r.Fixed)
}

// validate checks that whatever the decor can show is in its set: a fixed name, or every word of
// the lookup it is chosen by.
func (d decorConfig) validate(m Mapping) error {
	return errors.Join(
		d.Glyph.validate(m, "glyph", func(s string) bool { return IsGlyph(s) }),
		d.Ambient.validate(m, "ambient", func(s string) bool { return slices.Contains(ambients, Ambient(s)) }),
	)
}

func (r decorRef) validate(m Mapping, what string, known func(string) bool) error {
	switch {
	case r.From != "":
		words, ok := m.Results(r.From)
		if !ok {
			if _, has := m[r.From]; !has {
				return fmt.Errorf("%s: the map has no value %q (it has %v)", what, r.From, m.Names())
			}
			return fmt.Errorf("%s: %q is not a lookup, so what it gives is not known before it runs", what, r.From)
		}
		for _, w := range words {
			if w != "" && !known(w) {
				return fmt.Errorf("%s: %q can give %q, which is no %s", what, r.From, w, what)
			}
		}
	case r.Fixed != "" && !known(r.Fixed):
		return fmt.Errorf("%s: %q is no %s", what, r.Fixed, what)
	}
	return nil
}

// render is the decor of a frame. A word the set does not have is left out, though validate has
// already refused a configuration that could give one.
func (d decorConfig) render(v Values) Decor {
	pick := func(r decorRef) string {
		if r.From != "" {
			return textOf(scalar(v[r.From]))
		}
		return r.Fixed
	}
	var out Decor
	if g := pick(d.Glyph); IsGlyph(g) {
		out.Glyph = Glyph(g)
	}
	if a := Ambient(pick(d.Ambient)); slices.Contains(ambients, a) {
		out.Ambient = a
	}
	return out
}
