package widget

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// The mapping language: a selector into the tool's answer, then filters. It is data, never code: it
// reads, it cannot call, loop without bound or reach anything but the answer it is given.
//
//	expr   := path ( "|" filter )*
//	path   := ("$" | "@") step*          $ is the whole answer, @ the element of an "each"
//	step   := "." name | "[" index "]" | "[*]" | "[" quoted "]"
//	filter := name ( ":" arg )?
//
// A path with [*] yields a list; a filter that reads one value applies to each element of a list,
// an aggregate (count, first, last, sum, min, max, avg, join) folds it.

// The bounds of an expression and of what it may produce. Each refuses rather than truncates, except
// text, which is cut: a long string is still the answer, a long expression is not a selector.
const (
	maxExprBytes   = 256
	maxSteps       = 32
	maxFilters     = 8
	maxWildcards   = 3
	maxResults     = 1000
	maxTextRunes   = 500
	maxTruncate    = maxTextRunes
	maxNumberDigit = 6
)

// step is one move of a path: a field, an index (negative from the end) or every element.
type step struct {
	field string
	index int
	every bool
	isIdx bool
}

// filter is one filter with its argument ("" when none).
type filter struct {
	name string
	arg  string
	fn   filterFunc
}

// Expr is a parsed expression.
type Expr struct {
	src      string
	relative bool // starts at @
	steps    []step
	filters  []filter
}

// String is the expression as written.
func (e Expr) String() string { return e.src }

// ParseExpr parses an expression, refusing anything beyond the language and its bounds.
func ParseExpr(src string) (Expr, error) {
	if len(src) > maxExprBytes {
		return Expr{}, fmt.Errorf("expression longer than %d bytes", maxExprBytes)
	}
	if strings.ContainsFunc(src, unicode.IsControl) {
		return Expr{}, errors.New("expression carries a control character")
	}
	parts := splitPipes(src)
	path := strings.TrimSpace(parts[0])
	e := Expr{src: src}
	switch {
	case strings.HasPrefix(path, "$"):
	case strings.HasPrefix(path, "@"):
		e.relative = true
	default:
		return Expr{}, fmt.Errorf("%q: a selector starts with $ (the answer) or @ (the element)", src)
	}
	steps, err := parseSteps(path[1:])
	if err != nil {
		return Expr{}, fmt.Errorf("%q: %w", src, err)
	}
	e.steps = steps
	if len(parts)-1 > maxFilters {
		return Expr{}, fmt.Errorf("%q: more than %d filters", src, maxFilters)
	}
	for _, p := range parts[1:] {
		name, arg, _ := strings.Cut(strings.TrimSpace(p), ":")
		name = strings.TrimSpace(name)
		fn, ok := filters[name]
		if !ok {
			return Expr{}, fmt.Errorf("%q: unknown filter %q", src, name)
		}
		arg = unquote(strings.TrimSpace(arg))
		if err := fn.check(arg); err != nil {
			return Expr{}, fmt.Errorf("%q: filter %s: %w", src, name, err)
		}
		e.filters = append(e.filters, filter{name: name, arg: arg, fn: fn.apply})
	}
	return e, nil
}

// splitPipes splits at | outside quotes.
func splitPipes(s string) []string {
	var out []string
	var quote rune
	start := 0
	for i, r := range s {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote == 0 && (r == '"' || r == '\''):
			quote = r
		case quote == 0 && r == '|':
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}

func parseSteps(s string) ([]step, error) {
	var out []step
	wild := 0
	for s != "" {
		if len(out) == maxSteps {
			return nil, fmt.Errorf("more than %d steps", maxSteps)
		}
		switch s[0] {
		case '.':
			s = s[1:]
			n := strings.IndexAny(s, ".[")
			if n < 0 {
				n = len(s)
			}
			name := s[:n]
			if name == "" || strings.ContainsAny(name, " \"'*]") {
				return nil, fmt.Errorf("bad field name %q", name)
			}
			out = append(out, step{field: name})
			s = s[n:]
		case '[':
			end := strings.IndexByte(s, ']')
			if end < 0 {
				return nil, errors.New("unclosed [")
			}
			in := strings.TrimSpace(s[1:end])
			s = s[end+1:]
			switch {
			case in == "*":
				wild++
				if wild > maxWildcards {
					return nil, fmt.Errorf("more than %d [*]", maxWildcards)
				}
				out = append(out, step{every: true})
			case len(in) >= 2 && (in[0] == '"' || in[0] == '\'') && in[len(in)-1] == in[0]:
				out = append(out, step{field: in[1 : len(in)-1]})
			default:
				n, err := strconv.Atoi(in)
				if err != nil || n > maxResults || n < -maxResults {
					return nil, fmt.Errorf("bad index %q", in)
				}
				out = append(out, step{index: n, isIdx: true})
			}
		default:
			return nil, fmt.Errorf("unexpected %q", s[:1])
		}
	}
	return out, nil
}

// Wildcard reports whether the path yields a list.
func (e Expr) Wildcard() bool {
	for _, s := range e.steps {
		if s.every {
			return true
		}
	}
	return false
}

// Relative reports whether the expression starts at @.
func (e Expr) Relative() bool { return e.relative }

// evalEnv is what a filter may read besides its value: the time zone times are shown in.
type evalEnv struct {
	loc *time.Location
}

// Eval runs the expression over root ($) and elem (@). A missing field is null, never an error: an
// answer that lacks a value shows as nothing. Too many results are an error.
func (e Expr) Eval(root, elem any, env evalEnv) (any, error) {
	start := root
	if e.relative {
		start = elem
	}
	cur := []any{start}
	for _, s := range e.steps {
		var next []any
		for _, v := range cur {
			switch {
			case s.every:
				switch c := v.(type) {
				case []any:
					next = append(next, c...)
				case map[string]any:
					for _, k := range sortedKeys(c) {
						next = append(next, c[k])
					}
				}
			case s.isIdx:
				if l, ok := v.([]any); ok {
					i := s.index
					if i < 0 {
						i += len(l)
					}
					if i >= 0 && i < len(l) {
						next = append(next, l[i])
						continue
					}
				}
				next = append(next, nil)
			default:
				if m, ok := v.(map[string]any); ok {
					next = append(next, m[s.field])
					continue
				}
				next = append(next, nil)
			}
			if len(next) > maxResults {
				return nil, fmt.Errorf("%s: more than %d results", e.src, maxResults)
			}
		}
		cur = next
	}
	var out any
	if e.Wildcard() {
		out = cur
	} else if len(cur) == 1 {
		out = cur[0]
	}
	for _, f := range e.filters {
		var err error
		out, err = f.fn(out, f.arg, env)
		if err != nil {
			return nil, fmt.Errorf("%s: %s: %w", e.src, f.name, err)
		}
	}
	return clean(out), nil
}

// clean makes a value safe to show: text without control characters and cut to a length, numbers
// finite, records and lists cleaned throughout.
func clean(v any) any {
	switch t := v.(type) {
	case string:
		return cleanText(t)
	case float64:
		if math.IsNaN(t) || math.IsInf(t, 0) {
			return nil
		}
		return t
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = clean(e)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, e := range t {
			out[cleanText(k)] = clean(e)
		}
		return out
	default:
		return v
	}
}

func cleanText(s string) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "�")
	}
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return ' '
		case unicode.IsControl(r) || r == ' ' || r == ' ' || unicode.Is(unicode.Bidi_Control, r):
			return -1
		}
		return r
	}, s)
	if utf8.RuneCountInString(s) > maxTextRunes {
		s = string([]rune(s)[:maxTextRunes-1]) + "…"
	}
	return s
}
