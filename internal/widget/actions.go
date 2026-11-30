package widget

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// What a watch's actions write is text with values put in: "{status} — {where}". A value is shown,
// never interpreted: it is cleaned (no control characters, cut to a length) like everything the
// mapping reads, and nothing it says is parsed again.

var fillRe = regexp.MustCompile(`\{([a-z][a-zA-Z0-9_]{0,31})\}`)

const maxTextTemplate = 400

// text is a template of an action's.
type text string

// check refuses a template that is too long or names a value the mapping does not produce.
func (t text) check(m Mapping, what string, required bool) error {
	switch {
	case required && strings.TrimSpace(string(t)) == "":
		return fmt.Errorf("%s: empty", what)
	case utf8.RuneCountInString(string(t)) > maxTextTemplate:
		return fmt.Errorf("%s: longer than %d characters", what, maxTextTemplate)
	}
	var errs []error
	for _, sub := range fillRe.FindAllStringSubmatch(string(t), -1) {
		errs = append(errs, needsValue(m, what, sub[1]))
	}
	return errors.Join(errs...)
}

// fill puts the values in.
func (t text) fill(vs Values) string {
	return cleanText(fillRe.ReplaceAllStringFunc(string(t), func(m string) string {
		return textOf(scalar(vs[m[1:len(m)-1]]))
	}))
}
