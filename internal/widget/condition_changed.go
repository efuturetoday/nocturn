package widget

import (
	"encoding/json"
	"reflect"
)

// changed holds when a value differs from the run before: a parcel's status moved on. The first run
// has nothing to differ from and never holds.
type changedConfig struct {
	Value string `json:"value"`
}

type changed struct{ c changedConfig }

func newChanged(c changedConfig) (Condition, error) { return changed{c}, nil }

func (c changed) Validate(m Mapping) error { return needsValue(m, "changed", c.c.Value) }

func (c changed) Holds(o Observation) bool {
	if !o.HasPrevious {
		return false
	}
	return !sameValue(o.Values[c.c.Value], o.Previous[c.c.Value])
}

// sameValue compares two values as their JSON: a value read back from the store is the same value
// it was when it was written.
func sameValue(a, b any) bool {
	ja, errA := json.Marshal(a)
	jb, errB := json.Marshal(b)
	if errA != nil || errB != nil {
		return reflect.DeepEqual(a, b)
	}
	return string(ja) == string(jb)
}
