package permtree_test

import (
	"testing"

	"github.com/efuturetoday/nocturn/internal/permtree"
)

// A cell is read by its name, the one way every surface reads it; unset is never one to write.
func TestParseCell(t *testing.T) {
	for in, want := range map[string]permtree.Cell{"allow": permtree.Allow, "ask": permtree.Ask, "off": permtree.Off} {
		if got, err := permtree.ParseCell(in); err != nil || got != want {
			t.Errorf("ParseCell(%q) = %v, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "yes", "Allow", "unset"} {
		if _, err := permtree.ParseCell(in); err == nil {
			t.Errorf("ParseCell(%q) accepted", in)
		}
	}
}
