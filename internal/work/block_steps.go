package work

// BlockSteps shows the strings at its path, numbered.
const BlockSteps = "steps"

type stepsBlock struct{}

var _ BlockKind = stepsBlock{}

func (stepsBlock) Name() string { return BlockSteps }

func (stepsBlock) CheckEntry(t Type, b Block) error {
	if err := plain(b); err != nil {
		return err
	}
	return checkPath(t, b.Path, true, shapeTexts)
}

func (stepsBlock) CheckData(b Block, data any) error { return checkValue(data, b.Path, shapeTexts) }

func (stepsBlock) Shows(b Block) []Shown { return []Shown{{Key: dataKey(b.Path), Label: b.Label}} }
