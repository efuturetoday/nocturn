package work

// BlockMarkdown shows the markdown at its path, or the item's body without one.
const BlockMarkdown = "markdown"

type markdownBlock struct{}

var _ BlockKind = markdownBlock{}

func (markdownBlock) Name() string { return BlockMarkdown }

func (markdownBlock) CheckEntry(t Type, b Block) error {
	if err := plain(b); err != nil {
		return err
	}
	return checkPath(t, b.Path, false, shapeText)
}

func (markdownBlock) CheckData(b Block, data any) error {
	if b.Path == "" {
		return nil
	}
	return checkValue(data, b.Path, shapeText)
}

func (markdownBlock) Shows(b Block) []Shown {
	if b.Path == "" {
		return []Shown{{Key: "body", Label: b.Label}}
	}
	return []Shown{{Key: dataKey(b.Path), Label: b.Label}}
}
