package permtree

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Rule is one cell set at one place: a node, optionally a target pattern under it, for one holder.
type Rule struct {
	// Node is the node the rule sits on: a tool, a secret, or a group of them ("mcp/portainer").
	Node string `json:"node"`
	// Target is a pattern under a tool with a target type, "" for the node itself.
	Target string `json:"target,omitempty"`
	Holder Holder `json:"holder"`
	Cell   Cell   `json:"cell"`
	// Until is when a timed rule stops counting; zero is no expiry. Only a chat's own column is timed,
	// and it always is.
	Until time.Time `json:"until,omitzero"`
	// Locked keeps answers from setting Allow at this place and below it, for every holder.
	Locked bool   `json:"locked,omitempty"`
	Source Source `json:"source"`
}

// Expired reports whether a timed rule has run out at now. An expired rule decides nothing.
func (r Rule) Expired(now time.Time) bool { return !r.Until.IsZero() && !now.Before(r.Until) }

// Validate refuses a rule that could not have been set by any of the ways cells change: a bad node,
// holder, cell or source; a target pattern on a secret; a lock that allows or expires; a chat's own
// column without an expiry, or an expiry anywhere else; and an Allow from an answer outside the chat
// columns, which only the owner may set.
func (r Rule) Validate() error {
	if err := validNodeID(r.Node); err != nil {
		return err
	}
	if err := r.Holder.Validate(); err != nil {
		return err
	}
	if err := r.Source.Validate(); err != nil {
		return err
	}
	_, timed := r.Holder.chatID()
	switch {
	case r.Cell != Off && r.Cell != Ask && r.Cell != Allow:
		return errorf("%s: cell %s is not a rule", r.place(), r.Cell)
	case r.Target != "" && isSecret(r.Node):
		return errorf("%s: a secret has destinations, not target patterns", r.place())
	case r.Target != "" && !validPattern(r.Target):
		return errorf("%s: target pattern carries control characters or surrounding space", r.place())
	case r.Locked && (r.Cell == Allow || !r.Until.IsZero()):
		return errorf("%s: a lock holds Off or Ask, without expiry", r.place())
	case timed && (r.Until.IsZero() || r.Cell != Allow):
		return errorf("%s: a chat's own column holds only timed Allows", r.place())
	case !timed && !r.Until.IsZero():
		return errorf("%s: only a chat's own column is timed", r.place())
	case strings.HasPrefix(string(r.Holder), extPrefix) && r.Source.answer():
		return errorf("%s: an answer sets nothing for an extension's own code", r.place())
	case r.Holder.standing() && r.Source.answer():
		return errorf("%s: an answer sets nothing for a widget or a watch", r.place())
	case r.Cell == Allow && r.Source.answer() && !timed && r.Holder != Chat:
		return errorf("%s: an answer cannot allow for %s", r.place(), r.Holder)
	}
	return nil
}

// validPattern accepts a target pattern: not empty, no control character, no space at either end. A
// space inside is a command's (an ssh pattern, "fw.example docker ps *"); the other types' matchers
// never match one.
func validPattern(s string) bool {
	if s == "" || strings.TrimSpace(s) != s {
		return false
	}
	for _, r := range s {
		if r < ' ' || r == 0x7f {
			return false
		}
	}
	return true
}

func (r Rule) place() string {
	if r.Target == "" {
		return fmt.Sprintf("%s for %s", r.Node, r.Holder)
	}
	return fmt.Sprintf("%s [%s] for %s", r.Node, r.Target, r.Holder)
}

// Validate checks every rule, refuses a default in the stored layer (defaults are computed, never
// stored), and refuses two rules for one place and holder: which of them counts would be a guess.
func Validate(rules []Rule) error {
	type key struct {
		node, target string
		holder       Holder
	}
	seen := make(map[key]bool, len(rules))
	var errs []error
	for _, r := range rules {
		if err := r.Validate(); err != nil {
			errs = append(errs, err)
			continue
		}
		if r.Source == SourceDefault {
			errs = append(errs, errorf("%s: defaults are not stored", r.place()))
		}
		k := key{r.Node, r.Target, r.Holder}
		if seen[k] {
			errs = append(errs, errorf("%s: set twice", r.place()))
		}
		seen[k] = true
	}
	return errors.Join(errs...)
}

// sortRules orders rules by node, target and holder, so a written file is stable.
func sortRules(rules []Rule) {
	slices.SortFunc(rules, func(a, b Rule) int {
		return cmp.Or(
			strings.Compare(a.Node, b.Node),
			strings.Compare(a.Target, b.Target),
			strings.Compare(string(a.Holder), string(b.Holder)),
		)
	})
}

func errorf(format string, a ...any) error { return fmt.Errorf("permtree: "+format, a...) }
