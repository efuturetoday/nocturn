package show

import (
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
)

// What a chart may make of its data. Vega runs on the app's own thread, so a spec that makes rows,
// bins or ticks by the billion freezes the app each time its chat is opened. These bounds are fixed,
// not settings, and the app checks the same ones (mobile/src/app/shared/blocks/chart.ts).
const (
	// maxChartRows is the most rows a spec's data may come to after its transforms, counted at
	// their most: about what the inline data of a block could hold at one row a byte or two.
	maxChartRows = 100_000
	// maxChartSteps is the most points one transform or axis may make: density and quantile points,
	// bins, ticks.
	maxChartSteps = 1000
)

// generators are the data Vega-Lite makes rather than reads: a sequence of numbers, a sphere, a
// graticule, each as large as a number in the spec says.
var generators = []string{"sequence", "sphere", "graticule"}

// exprKeys hold expressions (or, under filter, the logical composition of some).
var exprKeys = []string{"calculate", "filter", "expr", "test", "signal", "update"}

// growing are the expression functions that make an array or a string as long as a number says.
var growing = regexp.MustCompile(`\b(sequence|pad)\s*\(`)

// specCheck walks a Vega-Lite spec's structure (inline data aside) and refuses what reaches outside
// the block or makes more than it may: a "url" (remote data, an image mark's source), an "href" (a
// mark that opens a link), generated data, an expression that grows by a number, bins, ticks and
// transform points past maxChartSteps, and transforms that bring the rows past maxChartRows. Inline
// data is not the spec's structure, so its rows are not walked: a field may be called url.
type specCheck struct {
	// longest is the longest array inside the inline rows: what one flatten multiplies them by.
	longest float64
}

func checkSpec(spec map[string]any) error {
	rows, longest := inlineRows(spec)
	c := specCheck{longest: max(longest, 1)}
	if rows > maxChartRows {
		return fmt.Errorf("spec: %.0f rows of data, at most %d: show fewer (aggregate, or the top ones)", rows, maxChartRows)
	}
	return c.walk("spec", spec, rows, false)
}

func (c specCheck) walk(path string, v any, rows float64, expr bool) error {
	switch n := v.(type) {
	case map[string]any:
		if t, ok := n["transform"].([]any); ok {
			var err error
			if rows, err = c.transforms(path+".transform", t, rows); err != nil {
				return err
			}
		}
		for _, k := range slices.Sorted(maps.Keys(n)) {
			if err := c.key(path, k, n[k], rows, expr); err != nil {
				return err
			}
		}
	case []any:
		for i, child := range n {
			if err := c.walk(fmt.Sprintf("%s[%d]", path, i), child, rows, expr); err != nil {
				return err
			}
		}
	case string:
		if expr && growing.MatchString(n) {
			return fmt.Errorf("%s: %s() makes as much as a number says; it is not taken", path, growing.FindStringSubmatch(n)[1])
		}
	}
	return nil
}

func (c specCheck) key(path, k string, v any, rows float64, expr bool) error {
	at := path + "." + k
	switch {
	case k == "url":
		return fmt.Errorf("%s: data must be inline (\"values\"); nothing is fetched", at)
	case k == "href":
		return fmt.Errorf("%s: links are not shown; leave out href", at)
	case k == "values" || k == "datasets":
		return nil
	case slices.Contains(generators, k):
		return fmt.Errorf("%s: generated data is not taken; put the rows in \"values\"", at)
	case k == "bin":
		if err := checkBin(at, v); err != nil {
			return err
		}
	case k == "tickCount":
		if _, err := count(at, v, "a number of ticks"); err != nil {
			return err
		}
	case k == "keyvals":
		if _, ok := v.([]any); !ok {
			return fmt.Errorf("%s: a list of keys; a generated sequence is not taken", at)
		}
	case k == "impute":
		// In an encoding, impute fills the cross product of its keys and the other channels' groups.
		if m, ok := v.(map[string]any); ok {
			keys, _ := m["keyvals"].([]any)
			if err := checkRows(at, rows*(rows+float64(len(keys)))); err != nil {
				return err
			}
		}
	}
	return c.walk(at, v, rows, expr || slices.Contains(exprKeys, k))
}

// transforms returns the rows a view's transforms may come to, refusing those that make too many.
func (c specCheck) transforms(path string, list []any, rows float64) (float64, error) {
	for i, raw := range list {
		t, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		at := fmt.Sprintf("%s[%d]", path, i)
		grouped := rows
		if g, _ := t["groupby"].([]any); len(g) == 0 {
			grouped = 1
		}
		switch {
		case t["flatten"] != nil:
			rows *= c.longest
		case t["fold"] != nil:
			f, _ := t["fold"].([]any)
			rows *= max(float64(len(f)), 1)
		case t["density"] != nil:
			points := 0.0
			for _, k := range []string{"steps", "minsteps", "maxsteps"} {
				if s, ok := t[k]; ok {
					n, err := count(at+"."+k, s, "a number of points")
					if err != nil {
						return 0, err
					}
					points = max(points, n)
				}
			}
			if points == 0 {
				points = 200 // Vega's own maxsteps
			}
			rows = grouped * points
		case t["quantile"] != nil:
			points := 100.0 // Vega's own step, 0.01
			if p, ok := t["probs"].([]any); ok {
				points = float64(len(p))
			} else if s, ok := t["step"].(float64); ok {
				if s <= 0 {
					return 0, fmt.Errorf("%s.step: must be above 0", at)
				}
				points = math.Ceil(1 / s)
			}
			if points > maxChartSteps {
				return 0, fmt.Errorf("%s: %.0f quantiles, at most %d", at, points, maxChartSteps)
			}
			rows = grouped * points
		case t["impute"] != nil:
			keys, _ := t["keyvals"].([]any)
			if grouped == 1 {
				rows += float64(len(keys))
			} else {
				rows *= rows + float64(len(keys))
			}
		}
		if err := checkRows(at, rows); err != nil {
			return 0, err
		}
	}
	return rows, nil
}

// checkBin refuses bins a spec would have by the billion: maxbins is bounded, a step needs the
// extent it divides, and a list of steps to choose from is not taken.
func checkBin(path string, v any) error {
	b, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	if m, ok := b["maxbins"]; ok {
		if _, err := count(path+".maxbins", m, "a number of bins"); err != nil {
			return err
		}
	}
	if _, ok := b["steps"]; ok {
		return fmt.Errorf("%s.steps: not taken; set maxbins (at most %d)", path, maxChartSteps)
	}
	s, ok := b["step"]
	if !ok {
		return nil
	}
	step, _ := s.(float64)
	ext, _ := b["extent"].([]any)
	if step <= 0 || len(ext) != 2 {
		return fmt.Errorf("%s.step: a step above 0 with the extent it divides (\"extent\": [lo, hi]), or maxbins instead", path)
	}
	lo, okLo := ext[0].(float64)
	hi, okHi := ext[1].(float64)
	if !okLo || !okHi {
		return fmt.Errorf("%s.extent: two numbers", path)
	}
	if n := math.Abs(hi-lo) / step; n > maxChartSteps {
		return fmt.Errorf("%s: %.0f bins, at most %d: a larger step", path, n, maxChartSteps)
	}
	return nil
}

// count reads a count a spec gives (ticks, bins, points): a number up to maxChartSteps.
func count(path string, v any, what string) (float64, error) {
	n, ok := v.(float64)
	if !ok || n < 0 {
		return 0, fmt.Errorf("%s: %s, at most %d", path, what, maxChartSteps)
	}
	if n > maxChartSteps {
		return 0, fmt.Errorf("%s: %.0f, at most %d", path, n, maxChartSteps)
	}
	return n, nil
}

// checkRows refuses a count of rows past maxChartRows.
func checkRows(path string, rows float64) error {
	if rows > maxChartRows {
		return fmt.Errorf("%s: may make %.0f rows, at most %d: show fewer, or aggregate first", path, rows, maxChartRows)
	}
	return nil
}

// inlineRows counts the rows of every "values" and "datasets" in the spec, conservatively (text is
// a row every two characters, an object a row per value in it), and the longest array inside a row.
func inlineRows(v any) (rows, longest float64) {
	switch n := v.(type) {
	case map[string]any:
		for k, child := range n {
			switch k {
			case "values":
				r, l := dataRows(child)
				rows, longest = rows+r, max(longest, l)
			case "datasets":
				if sets, ok := child.(map[string]any); ok {
					for _, set := range sets {
						r, l := dataRows(set)
						rows, longest = rows+r, max(longest, l)
					}
				}
			default:
				r, l := inlineRows(child)
				rows, longest = rows+r, max(longest, l)
			}
		}
	case []any:
		for _, child := range n {
			r, l := inlineRows(child)
			rows, longest = rows+r, max(longest, l)
		}
	}
	return rows, longest
}

// dataRows counts one inline dataset's rows and the longest array inside them.
func dataRows(v any) (rows, longest float64) {
	switch n := v.(type) {
	case []any:
		for _, row := range n {
			longest = max(longest, longestArray(row))
		}
		return float64(len(n)), longest
	case string:
		return float64(len(n)/2 + 1), 0
	default:
		return countValues(v), longestArray(v)
	}
}

// longestArray is the length of the longest array anywhere in v.
func longestArray(v any) float64 {
	switch n := v.(type) {
	case []any:
		l := float64(len(n))
		for _, c := range n {
			l = max(l, longestArray(c))
		}
		return l
	case map[string]any:
		l := 0.0
		for _, c := range n {
			l = max(l, longestArray(c))
		}
		return l
	}
	return 0
}

// countValues is how many JSON values v holds, itself included.
func countValues(v any) float64 {
	switch n := v.(type) {
	case []any:
		total := 1.0
		for _, c := range n {
			total += countValues(c)
		}
		return total
	case map[string]any:
		total := 1.0
		for _, c := range n {
			total += countValues(c)
		}
		return total
	}
	return 1
}
