package work

// BlockPlace shows the item's place.
const BlockPlace = "place"

type placeBlock struct{}

var _ BlockKind = placeBlock{}

func (placeBlock) Name() string { return BlockPlace }

func (placeBlock) CheckEntry(_ Type, b Block) error {
	if err := noPath(b); err != nil {
		return err
	}
	return plain(b)
}

func (placeBlock) CheckData(Block, any) error { return nil }

func (placeBlock) Shows(b Block) []Shown { return []Shown{{Key: "place", Label: b.Label}} }
