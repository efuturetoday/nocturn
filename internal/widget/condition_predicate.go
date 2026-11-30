package widget

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// predicate holds when comparisons over the values hold, all of them or any: status is "out for
// delivery" or "delivered". Like a threshold it holds on the run it becomes true, unless EveryRun.
type predicateConfig struct {
	All      []comparison `json:"all,omitempty"`
	Any      []comparison `json:"any,omitempty"`
	EveryRun bool         `json:"everyRun,omitempty"`
}

// comparison is one test of one value: eq, ne, lt, le, gt, ge against To; contains (text); in (To a
// list).
type comparison struct {
	Value string `json:"value"`
	Op    string `json:"op"`
	To    any    `json:"to"`
}

var comparisonOps = []string{"eq", "ne", "lt", "le", "gt", "ge", "contains", "in"}

const maxComparisons = 8

type predicate struct{ c predicateConfig }

func newPredicate(c predicateConfig) (Condition, error) {
	if (len(c.All) == 0) == (len(c.Any) == 0) {
		return nil, errors.New("a predicate has all or any, one of them")
	}
	if len(c.All)+len(c.Any) > maxComparisons {
		return nil, fmt.Errorf("at most %d comparisons", maxComparisons)
	}
	for _, cmp := range append(slices.Clone(c.All), c.Any...) {
		if !slices.Contains(comparisonOps, cmp.Op) {
			return nil, fmt.Errorf("op %q (want %v)", cmp.Op, comparisonOps)
		}
		if _, isList := cmp.To.([]any); isList != (cmp.Op == "in") {
			return nil, fmt.Errorf("op %s: to must be a list for in, and only for in", cmp.Op)
		}
	}
	return predicate{c}, nil
}

func (p predicate) Validate(m Mapping) error {
	var errs []error
	for _, cmp := range append(slices.Clone(p.c.All), p.c.Any...) {
		errs = append(errs, needsValue(m, "predicate", cmp.Value))
	}
	return errors.Join(errs...)
}

func (p predicate) eval(vs Values) bool {
	if len(p.c.All) > 0 {
		for _, cmp := range p.c.All {
			if !cmp.holds(vs) {
				return false
			}
		}
		return true
	}
	for _, cmp := range p.c.Any {
		if cmp.holds(vs) {
			return true
		}
	}
	return false
}

func (p predicate) Holds(o Observation) bool {
	if !p.eval(o.Values) {
		return false
	}
	return p.c.EveryRun || !o.HasPrevious || !p.eval(o.Previous)
}

func (c comparison) holds(vs Values) bool {
	v := scalar(vs[c.Value])
	switch c.Op {
	case "eq":
		return equalish(v, c.To)
	case "ne":
		return !equalish(v, c.To)
	case "contains":
		return strings.Contains(strings.ToLower(textOf(v)), strings.ToLower(textOf(c.To)))
	case "in":
		l, _ := c.To.([]any)
		return slices.ContainsFunc(l, func(e any) bool { return equalish(v, e) })
	}
	a, ok1 := numberOf(v)
	b, ok2 := numberOf(c.To)
	if !ok1 || !ok2 {
		return false
	}
	switch c.Op {
	case "lt":
		return a < b
	case "le":
		return a <= b
	case "gt":
		return a > b
	case "ge":
		return a >= b
	}
	return false
}

// equalish compares as numbers when both are numbers, else as text, case folded.
func equalish(a, b any) bool {
	if x, ok := numberOf(a); ok {
		if y, ok := numberOf(b); ok {
			return x == y
		}
	}
	return strings.EqualFold(textOf(a), textOf(b))
}
