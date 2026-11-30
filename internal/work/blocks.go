package work

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/efuturetoday/nocturn/agentkit"
)

// A BlockKind is one kind of block a layout is made of ("checklist"): what an entry of it may say,
// what it reads of an item's data, and what it shows of an item. Each kind is a file of its own
// (block_<name>.go) and a line in blockKinds; nothing else switches over kinds, and a layout names one
// by its name, which is all the wire and a stored type carry.
type BlockKind interface {
	// Name is the kind's name: what a layout entry's Block holds.
	Name() string
	// CheckEntry says what is wrong with entry b of type t's layout: a path the kind needs or takes none
	// of, facts, actions or a label it has no use for, data at its path the type's schema does not shape
	// as the kind reads it, or a type whose items lack what the kind shows.
	CheckEntry(t Type, b Block) error
	// CheckData says what is wrong with an item's data (decoded JSON, nil for none) as entry b reads it;
	// nil when there is nothing at its paths, since an empty block draws nothing.
	CheckData(b Block, data any) error
	// Shows is what entry b needs from an item: the content fields it shows (a key of ContentKeys, or
	// "data/<name>" for a field of the data), each with the label the layout gives it there.
	Shows(b Block) []Shown
}

// Shown is one content field of an item a block shows, and the label the layout gives it there (empty
// for none).
type Shown struct {
	Key   string
	Label string
}

// blockKinds is every kind of block a layout may use. A new kind is a file and a line here.
var blockKinds = []BlockKind{
	imagesBlock{},
	factsBlock{},
	checklistBlock{},
	stepsBlock{},
	markdownBlock{},
	linksBlock{},
	placeBlock{},
	attachmentsBlock{},
	callBlock{},
}

// BlockKinds is every kind of block a layout may use.
func BlockKinds() []BlockKind { return slices.Clone(blockKinds) }

// BlockKindOf is the kind of block called name; false when no kind is.
func BlockKindOf(name string) (BlockKind, bool) {
	i := slices.IndexFunc(blockKinds, func(k BlockKind) bool { return k.Name() == name })
	if i < 0 {
		return nil, false
	}
	return blockKinds[i], true
}

// CheckLayout says what is wrong with t's layout: none at all, an entry of a kind there is none of, or
// one its kind refuses. A type is checked where it is declared: the built-ins by a test, a later
// source's types where it reads them.
func CheckLayout(t Type) error {
	if len(t.Layout) == 0 {
		return fmt.Errorf("%s: no layout", t.Name)
	}
	var errs []error
	for i, b := range t.Layout {
		k, ok := BlockKindOf(b.Block)
		if !ok {
			errs = append(errs, fmt.Errorf("%s: layout/%d: no block is called %q (blocks: %s)", t.Name, i, b.Block, blockNames()))
			continue
		}
		if err := k.CheckEntry(t, b); err != nil {
			errs = append(errs, fmt.Errorf("%s: layout/%d (%s): %w", t.Name, i, b.Block, err))
		}
	}
	return errors.Join(errs...)
}

// checkBlocks is what the blocks of t's layout find wrong with data (decoded JSON). An entry of a kind
// there is none of reads nothing: CheckLayout refuses it where the type is declared.
func checkBlocks(t Type, data any) error {
	var errs []error
	for _, b := range t.Layout {
		if k, ok := BlockKindOf(b.Block); ok {
			errs = append(errs, k.CheckData(b, data))
		}
	}
	return errors.Join(errs...)
}

func blockNames() string {
	names := make([]string, 0, len(blockKinds))
	for _, k := range blockKinds {
		names = append(names, k.Name())
	}
	return strings.Join(names, ", ")
}

// What the kinds share: how an entry's path is checked against the type's schema and an item's data.

// A shape is what a block reads at a path (a string, a list of strings …): one check for a schema,
// where a type is declared, and one for a value, where an item is written.
type shape struct {
	// what the shape is, in an error ("a string or a list of strings").
	what   string
	schema func(*agentkit.Schema) bool
	value  func(any) bool
}

func isType(s *agentkit.Schema, types ...agentkit.SchemaType) bool {
	return s != nil && slices.Contains(types, s.Type)
}

// shapeText is one string: a markdown block's text.
var shapeText = shape{
	what:   "a string",
	schema: func(s *agentkit.Schema) bool { return isType(s, agentkit.TypeString) },
	value:  func(v any) bool { _, ok := v.(string); return ok },
}

// shapeTexts is a string or a list of them: steps, links, image refs.
var shapeTexts = shape{
	what: "a string or a list of strings",
	schema: func(s *agentkit.Schema) bool {
		return isType(s, agentkit.TypeString) || (isType(s, agentkit.TypeArray) && isType(s.Items, agentkit.TypeString))
	},
	value: func(v any) bool {
		if _, ok := v.(string); ok {
			return true
		}
		list, ok := v.([]any)
		return ok && !slices.ContainsFunc(list, func(e any) bool { _, ok := e.(string); return !ok })
	},
}

// shapeFact is a string or a number: one fact of a facts block.
var shapeFact = shape{
	what: "a string or a number",
	schema: func(s *agentkit.Schema) bool {
		return isType(s, agentkit.TypeString, agentkit.TypeNumber, agentkit.TypeInteger)
	},
	value: func(v any) bool {
		switch v.(type) {
		case string, float64:
			return true
		}
		return false
	},
}

// checkPath says what is wrong with entry b's path: missing where need says it must be there, or there
// with data the type's schema does not shape as want.
func checkPath(t Type, path string, need bool, want shape) error {
	switch {
	case path == "" && need:
		return errors.New("needs a path into the data")
	case path == "":
		return nil
	case !strings.HasPrefix(path, "/"):
		return fmt.Errorf("path %q is no JSON pointer (/name)", path)
	case t.Schema == nil:
		return fmt.Errorf("path %s: a %s holds no data", path, t.Name)
	}
	if s := schemaAt(t.Schema, path); !want.schema(s) {
		return fmt.Errorf("path %s: the data there is not %s", path, want.what)
	}
	return nil
}

// checkValue says what is wrong with the value at path in data: something there that is not want.
func checkValue(data any, path string, want shape) error {
	v, ok := valueAt(data, path)
	if !ok || v == nil || want.value(v) {
		return nil
	}
	return fmt.Errorf("data%s: want %s", path, want.what)
}

// noPath refuses a path on an entry of a kind that shows a field of the item itself.
func noPath(b Block) error {
	if b.Path != "" {
		return fmt.Errorf("takes no path (it shows the item's own field), has %q", b.Path)
	}
	return nil
}

// plain refuses facts and actions on an entry of a kind that has no use for them.
func plain(b Block) error {
	switch {
	case len(b.Facts) > 0:
		return errors.New("takes no facts")
	case len(b.Actions) > 0:
		return errors.New("offers no actions")
	}
	return nil
}

// dataKey is the content field the data at path is part of ("data/ingredients" for /ingredients).
func dataKey(path string) string { return fieldData + path }

// schemaAt is the schema of the value at a JSON pointer in data of schema s; nil where s says nothing
// of it.
func schemaAt(s *agentkit.Schema, pointer string) *agentkit.Schema {
	for part := range strings.SplitSeq(strings.TrimPrefix(pointer, "/"), "/") {
		switch {
		case s == nil:
			return nil
		case s.Type == agentkit.TypeObject:
			s = s.Properties[unescape(part)]
		case s.Type == agentkit.TypeArray:
			s = s.Items
		default:
			return nil
		}
	}
	return s
}
