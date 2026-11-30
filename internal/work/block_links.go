package work

// BlockLinks shows the URL or URLs at its path.
const BlockLinks = "links"

type linksBlock struct{}

var _ BlockKind = linksBlock{}

func (linksBlock) Name() string { return BlockLinks }

func (linksBlock) CheckEntry(t Type, b Block) error {
	if err := plain(b); err != nil {
		return err
	}
	return checkPath(t, b.Path, true, shapeTexts)
}

func (linksBlock) CheckData(b Block, data any) error { return checkValue(data, b.Path, shapeTexts) }

func (linksBlock) Shows(b Block) []Shown { return []Shown{{Key: dataKey(b.Path), Label: b.Label}} }
