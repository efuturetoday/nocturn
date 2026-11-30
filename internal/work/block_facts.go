package work

import (
	"errors"
	"fmt"
)

// BlockFacts shows a row of short facts ("30 min · 4 portions"), each the value at its fact's path.
const BlockFacts = "facts"

type factsBlock struct{}

var _ BlockKind = factsBlock{}

func (factsBlock) Name() string { return BlockFacts }

func (factsBlock) CheckEntry(t Type, b Block) error {
	switch {
	case b.Path != "":
		return errors.New("takes no path: each fact has its own")
	case b.Label != "":
		return errors.New("takes no label: each fact has its own")
	case len(b.Actions) > 0:
		return errors.New("offers no actions")
	case len(b.Facts) == 0:
		return errors.New("has no facts")
	}
	var errs []error
	for i, f := range b.Facts {
		if f.Label == "" {
			errs = append(errs, fmt.Errorf("facts/%d: no label", i))
		}
		if err := checkPath(t, f.Path, true, shapeFact); err != nil {
			errs = append(errs, fmt.Errorf("facts/%d: %w", i, err))
		}
	}
	return errors.Join(errs...)
}

func (factsBlock) CheckData(b Block, data any) error {
	var errs []error
	for _, f := range b.Facts {
		errs = append(errs, checkValue(data, f.Path, shapeFact))
	}
	return errors.Join(errs...)
}

func (factsBlock) Shows(b Block) []Shown {
	out := make([]Shown, 0, len(b.Facts))
	for _, f := range b.Facts {
		out = append(out, Shown{Key: dataKey(f.Path), Label: f.Label})
	}
	return out
}
