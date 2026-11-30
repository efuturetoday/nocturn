package widget

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// filterFunc turns a value into another. A value may be a list (a path with [*]); a filter that
// reads one value applies to each element.
type filterFunc func(v any, arg string, env evalEnv) (any, error)

// filterDef is one filter: how it applies and what its argument must be.
type filterDef struct {
	apply filterFunc
	check func(arg string) error
}

// filters are the filters the mapping language has, by name. Each is a small pure function; a new one
// is an entry here and nothing else.
var filters = map[string]filterDef{
	"number":   {each(toNumber), decimalsArg},
	"int":      {each(func(v any, _ string, _ evalEnv) (any, error) { return roundTo(v, "0") }), noArg},
	"text":     {each(func(v any, _ string, _ evalEnv) (any, error) { return textOf(v), nil }), noArg},
	"upper":    {each(func(v any, _ string, _ evalEnv) (any, error) { return strings.ToUpper(textOf(v)), nil }), noArg},
	"lower":    {each(func(v any, _ string, _ evalEnv) (any, error) { return strings.ToLower(textOf(v)), nil }), noArg},
	"trim":     {each(func(v any, _ string, _ evalEnv) (any, error) { return strings.TrimSpace(textOf(v)), nil }), noArg},
	"truncate": {each(truncate), countArg},
	"default":  {each(func(v any, arg string, _ evalEnv) (any, error) { return orDefault(v, arg), nil }), anyArg},
	"time":     {each(timeAs("15:04")), noArg},
	"date":     {each(timeAs("2006-01-02")), noArg},
	"iso":      {each(timeAs(time.RFC3339)), noArg},
	"minutes":  {each(scale(1.0 / 60)), noArg},
	"hours":    {each(scale(1.0 / 3600)), noArg},
	"count":    {func(v any, _ string, _ evalEnv) (any, error) { return float64(len(listOf(v))), nil }, noArg},
	"first":    {func(v any, _ string, _ evalEnv) (any, error) { return at(listOf(v), 0), nil }, noArg},
	"last":     {func(v any, _ string, _ evalEnv) (any, error) { l := listOf(v); return at(l, len(l)-1), nil }, noArg},
	"sum":      {fold(func(acc, x float64) float64 { return acc + x }, false), noArg},
	"min":      {fold(math.Min, true), noArg},
	"max":      {fold(math.Max, true), noArg},
	"avg":      {average, noArg},
	"join":     {join, anyArg},
}

func noArg(arg string) error {
	if arg != "" {
		return errors.New("takes no argument")
	}
	return nil
}

func anyArg(arg string) error {
	if len(arg) > 64 {
		return errors.New("argument longer than 64 bytes")
	}
	return nil
}

func decimalsArg(arg string) error {
	if arg == "" {
		return nil
	}
	n, err := strconv.Atoi(arg)
	if err != nil || n < 0 || n > maxNumberDigit {
		return fmt.Errorf("decimals must be 0 to %d", maxNumberDigit)
	}
	return nil
}

func countArg(arg string) error {
	n, err := strconv.Atoi(arg)
	if err != nil || n < 1 || n > maxTruncate {
		return fmt.Errorf("length must be 1 to %d", maxTruncate)
	}
	return nil
}

// each applies f to every element of a list, or to the value itself.
func each(f filterFunc) filterFunc {
	return func(v any, arg string, env evalEnv) (any, error) {
		if l, ok := v.([]any); ok {
			out := make([]any, len(l))
			for i, e := range l {
				r, err := f(e, arg, env)
				if err != nil {
					return nil, err
				}
				out[i] = r
			}
			return out, nil
		}
		return f(v, arg, env)
	}
}

// numberOf reads a number from a number, a numeric string or a bool; ok is false otherwise.
func numberOf(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, !math.IsNaN(t) && !math.IsInf(t, 0)
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case json.Number:
		f, err := t.Float64()
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(strings.ReplaceAll(t, ",", ".")), 64)
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	case bool:
		if t {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}

func toNumber(v any, arg string, _ evalEnv) (any, error) {
	if arg == "" {
		if f, ok := numberOf(v); ok {
			return f, nil
		}
		return nil, nil
	}
	return roundTo(v, arg)
}

func roundTo(v any, decimals string) (any, error) {
	f, ok := numberOf(v)
	if !ok {
		return nil, nil
	}
	d, _ := strconv.Atoi(decimals)
	p := math.Pow(10, float64(d))
	return math.Round(f*p) / p, nil
}

func scale(by float64) filterFunc {
	return func(v any, _ string, _ evalEnv) (any, error) {
		f, ok := numberOf(v)
		if !ok {
			return nil, nil
		}
		return f * by, nil
	}
}

// textOf is a value as text: a number without a trailing .0, null as "".
func textOf(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(t)
	default:
		return ""
	}
}

func truncate(v any, arg string, _ evalEnv) (any, error) {
	n, _ := strconv.Atoi(arg)
	r := []rune(textOf(v))
	if len(r) <= n {
		return string(r), nil
	}
	return string(r[:n]) + "…", nil
}

func orDefault(v any, arg string) any {
	if v == nil || v == "" {
		return arg
	}
	return v
}

// timeOf reads a time from RFC 3339 text or from Unix seconds (milliseconds when the number is too
// big to be seconds).
func timeOf(v any) (time.Time, bool) {
	switch t := v.(type) {
	case string:
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05", "2006-01-02"} {
			if tm, err := time.Parse(layout, strings.TrimSpace(t)); err == nil {
				return tm, true
			}
		}
	case float64:
		if math.IsNaN(t) || math.IsInf(t, 0) || math.Abs(t) > 1e15 {
			return time.Time{}, false
		}
		if math.Abs(t) > 1e11 {
			return time.UnixMilli(int64(t)), true
		}
		return time.Unix(int64(t), 0), true
	}
	return time.Time{}, false
}

func timeAs(layout string) filterFunc {
	return func(v any, _ string, env evalEnv) (any, error) {
		tm, ok := timeOf(v)
		if !ok {
			return nil, nil
		}
		loc := env.loc
		if loc == nil {
			loc = time.UTC
		}
		return tm.In(loc).Format(layout), nil
	}
}

func listOf(v any) []any {
	if l, ok := v.([]any); ok {
		return l
	}
	if v == nil {
		return nil
	}
	return []any{v}
}

func at(l []any, i int) any {
	if i < 0 || i >= len(l) {
		return nil
	}
	return l[i]
}

func numbers(v any) []float64 {
	var out []float64
	for _, e := range listOf(v) {
		if f, ok := numberOf(e); ok {
			out = append(out, f)
		}
	}
	return out
}

func fold(op func(acc, x float64) float64, needsOne bool) filterFunc {
	return func(v any, _ string, _ evalEnv) (any, error) {
		ns := numbers(v)
		if len(ns) == 0 {
			if needsOne {
				return nil, nil
			}
			return 0.0, nil
		}
		acc := ns[0]
		for _, x := range ns[1:] {
			acc = op(acc, x)
		}
		return acc, nil
	}
}

func average(v any, _ string, _ evalEnv) (any, error) {
	ns := numbers(v)
	if len(ns) == 0 {
		return nil, nil
	}
	sum := 0.0
	for _, x := range ns {
		sum += x
	}
	return sum / float64(len(ns)), nil
}

func join(v any, arg string, _ evalEnv) (any, error) {
	sep := arg
	if sep == "" {
		sep = ", "
	}
	parts := make([]string, 0, len(listOf(v)))
	for _, e := range listOf(v) {
		if s := textOf(e); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, sep), nil
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
