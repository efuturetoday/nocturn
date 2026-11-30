package work

import "fmt"

// BlockCall shows a draft's parked call, as an editor built from the tool's input schema.
const BlockCall = "call"

type callBlock struct{}

var _ BlockKind = callBlock{}

func (callBlock) Name() string { return BlockCall }

// CheckEntry: only an item of a parked type carries a call to show.
func (callBlock) CheckEntry(t Type, b Block) error {
	if !t.Parked {
		return fmt.Errorf("a %s parks no call to show", t.Name)
	}
	if err := noPath(b); err != nil {
		return err
	}
	return plain(b)
}

func (callBlock) CheckData(Block, any) error { return nil }

// Shows nothing of the content: a parked call is the item's workflow, answered and never restored.
func (callBlock) Shows(Block) []Shown { return nil }
