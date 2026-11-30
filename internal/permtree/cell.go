package permtree

import (
	"fmt"
	"strings"
)

// Cell is what a holder may do at a place in the tree. The zero value, Unset, is "nothing said here":
// it is never stored and never what Decide answers, so a forgotten field cannot mean allow.
type Cell uint8

const (
	// Unset says nothing; the cell takes what the tree above it says, by the inheritance rule.
	Unset Cell = iota
	// Off: the tool does not exist for the holder. It is not offered, and a call is refused.
	Off
	// Ask: a human is asked, where the holder's surface has one to ask.
	Ask
	// Allow: the call runs. It holds only where it was set; it is never inherited.
	Allow
)

var cellNames = [...]string{Unset: "unset", Off: "off", Ask: "ask", Allow: "allow"}

func (c Cell) String() string {
	if int(c) < len(cellNames) {
		return cellNames[c]
	}
	return fmt.Sprintf("Cell(%d)", uint8(c))
}

// MarshalText writes a set cell by name. Unset has no written form: a rule always says something.
func (c Cell) MarshalText() ([]byte, error) {
	if c == Unset || int(c) >= len(cellNames) {
		return nil, errorf("cell %s cannot be written", c)
	}
	return []byte(cellNames[c]), nil
}

// UnmarshalText reads "off", "ask" or "allow" and refuses anything else, "unset" included.
func (c *Cell) UnmarshalText(text []byte) error {
	got, err := ParseCell(string(text))
	if err != nil {
		return err
	}
	*c = got
	return nil
}

// ParseCell is the cell a rule names: "off", "ask" or "allow". Anything else, "unset" included, is
// refused: a rule always says something. Every surface reads a cell a person typed or sent by it.
func ParseCell(name string) (Cell, error) {
	switch name {
	case "off":
		return Off, nil
	case "ask":
		return Ask, nil
	case "allow":
		return Allow, nil
	}
	return Unset, errorf("%q is not a cell: allow, ask or off", name)
}

// stricter returns the more restrictive of two cells, an Unset one giving way to the other.
func stricter(a, b Cell) Cell {
	switch {
	case a == Unset:
		return b
	case b == Unset:
		return a
	case a < b:
		return a
	default:
		return b
	}
}

// Holder is a column of the tree: who the work is for, set by the surface that started it and never
// by the model.
type Holder string

// The holders without a name of their own.
const (
	// Chat is every chat the owner has.
	Chat Holder = "chat"
	// Voice is a spoken session.
	Voice Holder = "voice"
)

const (
	chatPrefix   = "chat:"
	agentPrefix  = "agent:"
	remotePrefix = "remote:"
	extPrefix    = "ext:"
	widgetPrefix = "widget:"
	watchPrefix  = "watch:"
)

// InChat is one chat's own column, which holds only the timed Allows ("for a while") its answers set.
// Its rules are seen together with Chat's.
func InChat(id string) Holder { return Holder(chatPrefix + id) }

// Agent is the column of the agent declared as name.
func Agent(name string) Holder { return Holder(agentPrefix + name) }

// Remote is the column of a remote device (a remote agent over MCP).
func Remote(device string) Holder { return Holder(remotePrefix + device) }

// Extension is the column of an extension's own code: what a plugin does by itself, not what the
// model asks of it. Only installing the extension, or the owner, sets its cells; no answer does.
func Extension(name string) Holder { return Holder(extPrefix + name) }

// Widget is the column of a widget: the tool calls the scheduler makes to refresh it, and the ones a
// person sets off with its action keys. It starts with nothing, as an agent does; accepting the
// widget's request writes what it may call.
func Widget(name string) Holder { return Holder(widgetPrefix + name) }

// Watch is the column of a watch: the tool calls the scheduler makes to look at what it watches. It
// starts with nothing, as an agent does; accepting the watch's request writes what it may call.
func Watch(name string) Holder { return Holder(watchPrefix + name) }

// HolderKind is what sort of holder a column is: whose surface sets it and what its name names.
type HolderKind string

// The holder kinds, one row each in holderKinds.
const (
	// KindChat is Chat and every chat's own column.
	KindChat HolderKind = "chat"
	// KindVoice is a spoken session.
	KindVoice HolderKind = "voice"
	// KindAgent is an agent declared in the workspace.
	KindAgent HolderKind = "agent"
	// KindRemote is a paired device calling tools as a remote agent.
	KindRemote HolderKind = "remote"
	// KindExtension is an extension's own code.
	KindExtension HolderKind = "ext"
	// KindWidget is a widget definition, or a plugin's widget template.
	KindWidget HolderKind = "widget"
	// KindWatch is a watch definition.
	KindWatch HolderKind = "watch"
)

// holderKind is one row of the register of holder kinds.
type holderKind struct {
	kind HolderKind
	// bare is the holder of a kind that has one without a name (Chat, Voice).
	bare Holder
	// prefix is what a named holder of the kind starts with, "" for none.
	prefix string
	// standing: the scheduler makes the calls, nobody watches them, and no answer may widen them.
	standing bool
	// caged: the holder can call nothing but what its own column names (an extension's code only the
	// base tools its manifest uses, its own credentials and the profile fields it declares; a widget
	// or a watch only what accepting its request wrote). Elsewhere a cell of it decides nothing.
	caged bool
}

// holderKinds is the register of holder kinds. It is closed on purpose (ADR-29): a holder kind is a
// security decision, made here once.
var holderKinds = [...]holderKind{
	{kind: KindChat, bare: Chat, prefix: chatPrefix},
	{kind: KindVoice, bare: Voice},
	{kind: KindAgent, prefix: agentPrefix},
	{kind: KindRemote, prefix: remotePrefix},
	{kind: KindExtension, prefix: extPrefix, caged: true},
	{kind: KindWidget, prefix: widgetPrefix, standing: true, caged: true},
	{kind: KindWatch, prefix: watchPrefix, standing: true, caged: true},
}

// HolderKinds lists every holder kind, in the register's order.
func HolderKinds() []HolderKind {
	out := make([]HolderKind, len(holderKinds))
	for i, k := range holderKinds {
		out[i] = k.kind
	}
	return out
}

// spec is the row of the holder's kind, and whether the holder is one of its forms with a usable name.
func (h Holder) spec() (holderKind, bool) {
	for _, k := range holderKinds {
		if k.bare != "" && h == k.bare {
			return k, true
		}
		if name, ok := strings.CutPrefix(string(h), k.prefix); k.prefix != "" && ok {
			return k, validName(name)
		}
	}
	return holderKind{}, false
}

// Kind is the holder's kind, "" for a holder that is none of the forms.
func (h Holder) Kind() HolderKind {
	k, ok := h.spec()
	if !ok {
		return ""
	}
	return k.kind
}

// Validate refuses a holder that is none of the forms the register knows, or one whose name is empty
// or carries space or control characters.
func (h Holder) Validate() error {
	k, ok := h.spec()
	switch {
	case ok:
		return nil
	case k.kind != "":
		return errorf("holder %q has no usable name", h)
	default:
		return errorf("unknown holder %q", h)
	}
}

// chatID returns the chat of an InChat holder.
func (h Holder) chatID() (string, bool) {
	id, ok := strings.CutPrefix(string(h), chatPrefix)
	return id, ok && id != ""
}

// standing reports whether the holder is a widget or a watch: a standing tool call the scheduler makes,
// which nobody watches and nobody's answer may widen.
func (h Holder) standing() bool {
	k, _ := h.spec()
	return k.standing
}

// caged reports whether the holder can call only what its own column names (holderKind.caged).
func (h Holder) caged() bool {
	k, _ := h.spec()
	return k.caged
}

// chain is the holders whose rules a holder sees, its own first: a chat's column also sees Chat's.
func (h Holder) chain() []Holder {
	if _, ok := h.chatID(); ok {
		return []Holder{h, Chat}
	}
	return []Holder{h}
}

func validName(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r <= ' ' || r == 0x7f {
			return false
		}
	}
	return true
}

// Source is where a rule came from, shown beside it: the owner's edit, an answer in a chat, an
// installation, a migration from what decided before, or code.
type Source string

const (
	// SourceOwner is the owner editing the tree, in the app or the terminal.
	SourceOwner Source = "owner"
	// SourceDefault is the layer computed from code. It is never stored.
	SourceDefault Source = "default"
)

const (
	answerPrefix  = "answer in chat "
	installPrefix = "installed with "
	migratePrefix = "migrated from "
)

// AnsweredIn is the source of a rule an answer to an ask in chat id set.
func AnsweredIn(id string) Source { return Source(answerPrefix + id) }

// InstalledWith is the source of a rule installing the extension ext set (its own credential).
func InstalledWith(ext string) Source { return Source(installPrefix + ext) }

// answer reports whether the rule came from an answer.
// MigratedFrom is the source of a rule carried over from what decided before the tree ("grants.json",
// "tools:", "mcp-server.json"). It counts as the owner's: what it carries over is what they had set.
func MigratedFrom(what string) Source { return Source(migratePrefix + what) }

func (s Source) answer() bool { return strings.HasPrefix(string(s), answerPrefix) }

// Validate refuses an empty or unknown source: a rule nobody can account for is not stored.
func (s Source) Validate() error {
	switch {
	case s == SourceOwner || s == SourceDefault:
		return nil
	case strings.HasPrefix(string(s), answerPrefix) && validName(string(s)[len(answerPrefix):]):
		return nil
	case strings.HasPrefix(string(s), installPrefix) && validName(string(s)[len(installPrefix):]):
		return nil
	case strings.HasPrefix(string(s), migratePrefix) && validName(string(s)[len(migratePrefix):]):
		return nil
	case s == "":
		return errorf("a rule without a source")
	default:
		return errorf("unknown source %q", s)
	}
}
