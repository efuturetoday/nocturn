package tui

import "testing"

// The verdict's title counts failures and errands apart and leaves out a kind that is not there.
func TestProblemSummaryCountsTheKindsApart(t *testing.T) {
	bad, errand := problem{Bad: true}, problem{}
	tests := []struct {
		name  string
		probs []problem
		want  string
	}{
		{"one failure", []problem{bad}, " 1 problem "},
		{"errands only", []problem{errand, errand}, " 2 errands "},
		{"both", []problem{errand, bad, bad}, " 2 problems · 1 errand "},
	}
	for _, tt := range tests {
		if got := problemSummary(tt.probs); got != tt.want {
			t.Errorf("%s: problemSummary = %q, want %q", tt.name, got, tt.want)
		}
	}
}
