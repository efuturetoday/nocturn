package permtree

import (
	"strings"

	"github.com/efuturetoday/nocturn/internal/kinds"
)

// Defaults is the tree's lowest layer, computed from code and never stored: the rules a holder has
// where nobody set one. Its rules carry SourceDefault and show in the tree as "default".
type Defaults interface {
	// Defaults returns the default rules of a holder. It is never asked for a chat's own column,
	// which has no defaults.
	Defaults(h Holder) []Rule
}

// Default is one row of a Table: the default cell of each kind of holder at one place. Unset leaves
// a kind of holder to whatever is above.
type Default struct {
	Node string
	// Target is a pattern under the node, "" for the node itself. A tool with a target type whose
	// default Allow is meant for every target says so with "*", as a stored rule would.
	Target string
	Chat   Cell
	Agent  Cell
	Remote Cell
	Voice  Cell
	// Locked keeps answers from setting Allow here, as a stored lock does.
	Locked bool
}

// Table is the default layer as data.
type Table []Default

var _ Defaults = Table(nil)

// Defaults returns the rows' cells for the kind of holder h is.
func (t Table) Defaults(h Holder) []Rule {
	var out []Rule
	for _, d := range t {
		var c Cell
		switch {
		case h == Chat:
			c = d.Chat
		case h == Voice:
			c = d.Voice
		case strings.HasPrefix(string(h), agentPrefix):
			c = d.Agent
		case strings.HasPrefix(string(h), remotePrefix):
			c = d.Remote
		}
		if c == Unset {
			continue
		}
		out = append(out, Rule{Node: d.Node, Target: d.Target, Holder: h, Cell: c, Locked: d.Locked, Source: SourceDefault})
	}
	return out
}

// FromSpec is the default row of a node from today's Kind spec: a chat follows the attended rule, an
// agent the unattended one, voice is Allow where the Kind lets it speak and Off elsewhere, and a
// remote device is Off, because what a remote agent may call is the owner's to expose.
func FromSpec(node, target string, s kinds.Spec) Default {
	voice := Off
	if s.Voice {
		voice = Allow
	}
	// An agent and a remote device get Off: what either may do is what the owner accepted for it
	// (an agent's tools: request, a remote device's column), never a Kind's default.
	return Default{Node: node, Target: target, Chat: fromRule(s.Attended), Agent: Off, Remote: Off, Voice: voice}
}

func fromRule(r kinds.Rule) Cell {
	switch r {
	case kinds.Allow:
		return Allow
	case kinds.Ask:
		return Ask
	default:
		return Unset
	}
}
