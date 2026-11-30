package widget

import "errors"

// stat is one number or word, large, with a trend against the run before: a fuel price, a
// temperature, a count.
type statConfig struct {
	// Value is the mapped value shown.
	Value string `json:"value"`
	// Unit is shown beside it ("€", "°C").
	Unit string `json:"unit,omitempty"`
	// Label says what it is; Caption names a mapped value shown under it (a station's name).
	Label   string `json:"label,omitempty"`
	Caption string `json:"caption,omitempty"`
	// NoTrend hides the arrow against the previous run.
	NoTrend bool `json:"noTrend,omitempty"`
	// Glyph and Ambient, a glyph beside the figure and an ambience behind it (decor.go).
	decorConfig
}

// StatModel is what a stat view draws.
type StatModel struct {
	Value   any    `json:"value" tstype:"string | number | boolean | null"`
	Unit    string `json:"unit,omitempty"`
	Label   string `json:"label,omitempty"`
	Caption string `json:"caption,omitempty"`
	Trend   *Trend `json:"trend,omitempty"`
	Decor   `tstype:",extends"`
}

// Trend is how a number moved since the run before.
type Trend struct {
	Direction TrendDirection `json:"direction"`
	Delta     float64        `json:"delta"`
}

// TrendDirection is up, down or flat.
type TrendDirection string

// The directions of a trend.
const (
	TrendUp   TrendDirection = "up"
	TrendDown TrendDirection = "down"
	TrendFlat TrendDirection = "flat"
)

type stat struct{ c statConfig }

func newStat(c statConfig) (View, error) {
	if len(c.Unit) > 16 || len(c.Label) > 80 {
		return nil, errors.New("unit or label too long")
	}
	return stat{c}, nil
}

func (s stat) Validate(m Mapping) error {
	if err := needsValue(m, "stat", s.c.Value); err != nil {
		return err
	}
	if s.c.Caption != "" {
		if err := needsValue(m, "stat caption", s.c.Caption); err != nil {
			return err
		}
	}
	return s.c.decorConfig.validate(m)
}

func (s stat) Render(f Frame) (any, error) {
	out := StatModel{Value: scalar(f.Values[s.c.Value]), Unit: s.c.Unit, Label: s.c.Label, Decor: s.c.render(f.Values)}
	if s.c.Caption != "" {
		out.Caption = textOf(f.Values[s.c.Caption])
	}
	if !s.c.NoTrend && f.HasPrevious {
		now, ok1 := numberOf(f.Values[s.c.Value])
		was, ok2 := numberOf(f.Previous[s.c.Value])
		if ok1 && ok2 {
			t := &Trend{Direction: TrendFlat, Delta: now - was}
			switch {
			case now > was:
				t.Direction = TrendUp
			case now < was:
				t.Direction = TrendDown
			}
			out.Trend = t
		}
	}
	return out, nil
}
