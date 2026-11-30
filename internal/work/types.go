package work

import (
	"slices"
	"strings"

	"github.com/efuturetoday/nocturn/agentkit"
)

// Type is a kind of item: what its data holds (Schema, nil for none) and how a surface lays it out
// (Layout, of the registered blocks, BlockKinds). A surface renders any type from its layout and has
// no code of its own per type.
type Type struct {
	Name  string
	Label string
	// Short is the type in a word of at most five letters, for a list's kind column.
	Short string
	// Description tells the model what an item of the type is for.
	Description string
	Schema      *agentkit.Schema
	Layout      []Block
	// Workflow says an item of the type has a status (and an assignee); one without is kept, not done.
	Workflow bool
	// Card says a collection of the type is shown as cards (an image, the title, the facts).
	Card bool
	// Parked says an item of the type is a parked call: made by the gate alone, carrying its Call,
	// never by a tool or the owner and never in a collection.
	Parked bool
	// Waits says an item of the type made for the owner waits on them (a question).
	Waits bool
}

// Block is one entry of a layout: the name of its kind (a BlockKind's, blocks.go) and what the kind
// takes of the rest. Path is a JSON pointer into the item's data ("/ingredients"); empty, a block shows
// the item's own field (the body, the attachments).
type Block struct {
	Block   string        `json:"block"`
	Path    string        `json:"path,omitempty"`
	Label   string        `json:"label,omitempty"`
	Facts   []Fact        `json:"facts,omitempty"`
	Actions []BlockAction `json:"actions,omitempty"`
}

// Fact is one fact of a facts block: a label and the value at a path.
type Fact struct {
	Label string `json:"label"`
	Path  string `json:"path"`
}

// BlockAction is an action a block offers (a checklist's ActionAddTo). Collection names the collection
// by its name, made when there is none; Label is what the key says.
type BlockAction struct {
	Action     string `json:"action"`
	Collection string `json:"collection"`
	Label      string `json:"label"`
}

// Types is the registry of item types. The built-in ones are Builtins; a later source (a plugin's
// declared types) is another Types the workspace joins in.
type Types interface {
	Type(name string) (Type, bool)
	List() []Type
}

// registry is a fixed list of types.
type registry []Type

func (r registry) Type(name string) (Type, bool) {
	i := slices.IndexFunc(r, func(t Type) bool { return t.Name == name })
	if i < 0 {
		return Type{}, false
	}
	return r[i], true
}

func (r registry) List() []Type { return slices.Clone(r) }

// Builtins is the built-in types. A type is a file of its own (type_<name>.go) and a line here.
func Builtins() Types { return registry{noteType, taskType, questionType, draftType, recipeType} }

// DefaultType is the type of an item made without one, outside a collection of another.
const DefaultType = TypeTask

// makeable is the names of the types a tool or the owner may make: all but the parked ones.
func makeable(t Types) string {
	var names []string
	for _, ty := range t.List() {
		if !ty.Parked {
			names = append(names, ty.Name)
		}
	}
	return strings.Join(names, ", ")
}
