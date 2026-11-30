package widget

import "errors"

// threshold holds when a number goes below or above a bound: E5 below 1.65 €, a delay above five
// minutes. It holds on the run that crosses, not on every run beyond, unless EveryRun says so — a
// price that stays low is not news twice.
type thresholdConfig struct {
	Value    string   `json:"value"`
	Below    *float64 `json:"below,omitempty"`
	Above    *float64 `json:"above,omitempty"`
	EveryRun bool     `json:"everyRun,omitempty"`
}

type threshold struct{ c thresholdConfig }

func newThreshold(c thresholdConfig) (Condition, error) {
	if (c.Below == nil) == (c.Above == nil) {
		return nil, errors.New("a threshold has a below or an above, one of them")
	}
	return threshold{c}, nil
}

func (t threshold) Validate(m Mapping) error { return needsValue(m, "threshold", t.c.Value) }

func (t threshold) beyond(vs Values) bool {
	n, ok := numberOf(scalar(vs[t.c.Value]))
	if !ok {
		return false
	}
	if t.c.Below != nil {
		return n < *t.c.Below
	}
	return n > *t.c.Above
}

func (t threshold) Holds(o Observation) bool {
	if !t.beyond(o.Values) {
		return false
	}
	return t.c.EveryRun || !o.HasPrevious || !t.beyond(o.Previous)
}
