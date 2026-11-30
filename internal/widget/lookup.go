package widget

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// A lookup turns what an answer says into the template's own words: a weather code into a glyph's
// name, a carrier's state into a level. It is a table, data like the rest of the mapping:
//
//	"sky": {"lookup": ["$.now.code", "$.now.day"],
//	        "table": {"0/0,1/0": "clear-night", "0,1": "clear", "61,63,65": "rain"},
//	        "otherwise": "cloudy"}
//
// The key is the text of each selector's value joined by "/" ("0/1": code 0, by day). A table key may
// list alternatives separated by ","; the longest key that the answer's key is, or begins with by
// whole "/" parts, wins, so "0/0" (code 0 at night) is chosen over "0" and "0" over nothing. A key no
// entry matches gives Otherwise, "" when it is not set. What a lookup gives is always one of the
// table's values or Otherwise: an answer can choose among them, never add to them.

// The bounds of a lookup.
const (
	maxLookupKeys    = 4
	maxLookupEntries = 64
	maxLookupBytes   = 64
)

// Selectors is a lookup's key: one selector, written as a string, or a list of them.
type Selectors []string

// UnmarshalJSON reads one selector or a list.
func (s *Selectors) UnmarshalJSON(data []byte) error {
	if t := bytes.TrimSpace(data); len(t) > 0 && t[0] == '"' {
		var one string
		if err := json.Unmarshal(data, &one); err != nil {
			return err
		}
		*s = Selectors{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(data, &many); err != nil {
		return err
	}
	*s = many
	return nil
}

// MarshalJSON writes one selector as a string.
func (s Selectors) MarshalJSON() ([]byte, error) {
	if len(s) == 1 {
		return json.Marshal(s[0])
	}
	return json.Marshal([]string(s))
}

// compiledLookup is a lookup parsed once, its table with every alternative a key of its own.
type compiledLookup struct {
	keys      []Expr
	table     map[string]string
	otherwise string
}

// compileLookup checks a lookup binding: one to four selectors of one value each, a table of short
// one-line words whose keys have no more parts than there are selectors, no key given twice.
func (b Binding) compileLookup() (compiledLookup, error) {
	if b.Each != "" || len(b.Fields) > 0 || b.Max != 0 {
		return compiledLookup{}, errors.New("a lookup is not an each")
	}
	if len(b.Lookup) == 0 || len(b.Lookup) > maxLookupKeys {
		return compiledLookup{}, fmt.Errorf("a lookup needs 1 to %d selectors", maxLookupKeys)
	}
	if len(b.Table) == 0 || len(b.Table) > maxLookupEntries {
		return compiledLookup{}, fmt.Errorf("a lookup needs a table of 1 to %d entries", maxLookupEntries)
	}
	l := compiledLookup{table: map[string]string{}, otherwise: b.Otherwise}
	var errs []error
	for _, src := range b.Lookup {
		e, err := ParseExpr(src)
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("lookup: %w", err))
		case e.Relative():
			errs = append(errs, fmt.Errorf("lookup %q: @ only means something inside an each", src))
		case e.Wildcard():
			errs = append(errs, fmt.Errorf("lookup %q: a key is one value, not a list", src))
		default:
			l.keys = append(l.keys, e)
		}
	}
	if err := lookupWord("otherwise", b.Otherwise); err != nil {
		errs = append(errs, err)
	}
	for key, value := range b.Table {
		if err := lookupWord(fmt.Sprintf("table %q", key), value); err != nil {
			errs = append(errs, err)
			continue
		}
		for alt := range strings.SplitSeq(key, ",") {
			alt = strings.TrimSpace(alt)
			switch {
			case alt == "" || len(alt) > maxLookupBytes || strings.ContainsFunc(alt, isControl):
				errs = append(errs, fmt.Errorf("table key %q: each alternative 1 to %d bytes of one line", key, maxLookupBytes))
			case strings.Count(alt, "/")+1 > len(b.Lookup):
				errs = append(errs, fmt.Errorf("table key %q has more parts than the lookup has selectors", alt))
			default:
				if _, twice := l.table[alt]; twice {
					errs = append(errs, fmt.Errorf("table key %q given twice", alt))
				}
				l.table[alt] = value
			}
		}
	}
	return l, errors.Join(errs...)
}

// lookupWord checks one of the words a lookup gives: short, one line.
func lookupWord(what, s string) error {
	if utf8.RuneCountInString(s) > maxLookupBytes || strings.ContainsFunc(s, isControl) {
		return fmt.Errorf("%s: a value of at most %d characters of one line", what, maxLookupBytes)
	}
	return nil
}

// apply reads the key out of the answer and looks it up: the longest entry the key is or begins with
// by whole parts, else Otherwise.
func (l compiledLookup) apply(answer any, env evalEnv) (any, error) {
	parts := make([]string, len(l.keys))
	for i, e := range l.keys {
		v, err := e.Eval(answer, nil, env)
		if err != nil {
			return nil, err
		}
		// A "/" an answer's value carries is no part's end: it would let the answer choose a key of
		// more parts than it gives. A unit separator never matches a table's key.
		parts[i] = strings.ReplaceAll(strings.TrimSpace(textOf(scalar(v))), "/", "\x1f")
	}
	for n := len(parts); n > 0; n-- {
		if v, ok := l.table[strings.Join(parts[:n], "/")]; ok {
			return v, nil
		}
	}
	return l.otherwise, nil
}
