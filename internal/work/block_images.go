package work

// BlockImages shows images: the refs at its path, or the item's image attachments without one.
const BlockImages = "images"

type imagesBlock struct{}

var _ BlockKind = imagesBlock{}

func (imagesBlock) Name() string { return BlockImages }

func (imagesBlock) CheckEntry(t Type, b Block) error {
	if err := plain(b); err != nil {
		return err
	}
	return checkPath(t, b.Path, false, shapeTexts)
}

func (imagesBlock) CheckData(b Block, data any) error {
	if b.Path == "" {
		return nil
	}
	return checkValue(data, b.Path, shapeTexts)
}

func (imagesBlock) Shows(b Block) []Shown {
	if b.Path == "" {
		return []Shown{{Key: "attachments", Label: b.Label}}
	}
	return []Shown{{Key: dataKey(b.Path), Label: b.Label}}
}
