package permtree

import (
	"errors"
	"slices"
	"strings"
	"time"
)

// Choice is what a human chose when asked. The zero value is no choice and is refused.
type Choice uint8

const (
	// Once lets this call run and changes nothing.
	Once Choice = iota + 1
	// ForAWhile sets a timed Allow in the asking chat's own column.
	ForAWhile
	// Always sets Allow in the Chat column.
	Always
)

// Answer is a human's reply to an ask: the choice, and optionally one of the widenings the target's
// type offers instead of the exact target.
type Answer struct {
	Choice Choice
	Widen  string
}

// Question is the ask an answer replies to: who asked, on which node, about which target ("" for a
// tool without a target mapping and for a secret).
type Question struct {
	Holder Holder
	Node   string
	Target string
}

// The refusals RuleFor gives that a caller may want to tell apart.
var (
	// ErrNotChat: only an ask in a chat can be answered beyond once. Agents, remote devices and voice
	// get Allow only from the owner editing the tree.
	ErrNotChat = errors.New("permtree: only a chat's ask can be remembered; the owner sets the rest")
	// ErrLocked: the place is locked to ask.
	ErrLocked = errors.New("permtree: locked, an answer cannot allow here")
	// ErrOff: the place is off for the holder, so nothing asked and nothing can be answered.
	ErrOff = errors.New("permtree: off, there was nothing to answer")
)

// RuleFor turns an answer into the rule to store, and reports whether there is one: Once has none.
// ForAWhile is an Allow in the asking chat's own column until now+while; Always an Allow in Chat's.
// Either sits on the asked target, or on the widening chosen, which must be one the target's type
// offers. The source is the answer in that chat.
//
// It refuses (ErrNotChat) to remember for anyone but a chat, refuses (ErrLocked) a locked place, and
// refuses (ErrOff) a call the tree has Off: an answer may lift Ask, never Off. A target that is itself
// a pattern is refused, so an answer about "*" cannot become a blank cheque.
func (t *Tree) RuleFor(q Question, a Answer, now time.Time, while time.Duration) (Rule, bool, error) {
	if err := q.Holder.Validate(); err != nil {
		return Rule{}, false, err
	}
	n, ok := t.nodes[q.Node]
	if !ok {
		return Rule{}, false, errorf("no node %q", q.Node)
	}
	switch a.Choice {
	case Once:
		return Rule{}, false, nil
	case ForAWhile, Always:
	default:
		return Rule{}, false, errorf("no choice in the answer")
	}
	chat, ok := q.Holder.chatID()
	if !ok {
		return Rule{}, false, ErrNotChat
	}

	pattern, p, err := answered(n, q.Target, a.Widen)
	if err != nil {
		return Rule{}, false, err
	}
	if t.locked(t.defaultsOf(q.Holder.chain()), p) {
		return Rule{}, false, ErrLocked
	}
	if t.resolve(q.Holder, p, now).Cell == Off {
		return Rule{}, false, ErrOff
	}

	r := Rule{Node: n.ID, Target: pattern, Holder: Chat, Cell: Allow, Source: AnsweredIn(chat)}
	if a.Choice == ForAWhile {
		if while <= 0 {
			return Rule{}, false, errorf("a while must be longer than nothing")
		}
		r.Holder, r.Until = q.Holder, now.Add(while)
	}
	return r, true, r.Validate()
}

// answered is the pattern an answer stores and the place it was asked about.
func answered(n Node, target, widen string) (string, place, error) {
	if n.Target == "" {
		if target != "" || widen != "" {
			return "", place{}, errorf("%s has no targets to answer about", n.ID)
		}
		return "", place{node: n.ID}, nil
	}
	if target == "" || strings.ContainsAny(target, "*?[]\\") {
		return "", place{}, errorf("%s: %q is not one target", n.ID, target)
	}
	p := place{node: n.ID, target: func(pat string) bool { return n.Target.Match(pat, target) }}
	if widen == "" {
		return target, p, nil
	}
	if !slices.Contains(n.Target.Widen(target), widen) {
		return "", place{}, errorf("%s: %q is not a widening %s offers for %q", n.ID, widen, n.Target, target)
	}
	return widen, p, nil
}
