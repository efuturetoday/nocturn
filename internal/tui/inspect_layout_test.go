package tui

import (
	"slices"
	"testing"
)

// The board and the grid pages are dealt by the same rule: in order, across, the remainder on the
// last row. A row that came out longer than cols would push a box off the right edge.
func TestDealRowsKeepsTheOrderAndTheWidth(t *testing.T) {
	tests := []struct {
		name  string
		items []int
		cols  int
		want  [][]int
	}{
		{"nothing", nil, 2, [][]int{}},
		{"even", []int{1, 2, 3, 4}, 2, [][]int{{1, 2}, {3, 4}}},
		{"a remainder", []int{1, 2, 3, 4, 5, 6, 7}, 2, [][]int{{1, 2}, {3, 4}, {5, 6}, {7}}},
		{"wider than the list", []int{1, 2}, 3, [][]int{{1, 2}}},
		// A page that forgot to say how many columns it wants still draws, one to a row.
		{"no columns given", []int{1, 2}, 0, [][]int{{1}, {2}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := dealRows(tt.items, tt.cols)
			if !slices.EqualFunc(got, tt.want, slices.Equal) {
				t.Errorf("dealRows(%v, %d) = %v, want %v", tt.items, tt.cols, got, tt.want)
			}
		})
	}
}
