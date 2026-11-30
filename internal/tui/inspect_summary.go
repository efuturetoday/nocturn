package tui

import (
	"fmt"
	"strings"

	"github.com/efuturetoday/nocturn/internal/view"
)

// Families per line on the tools section, directories per line on the knowledge section.
const (
	familiesPerLine = 5
	docDirsPerLine  = 4
)

// tallyLines packs tallies, biggest first as the overview orders them, into at most lines lines of
// perLine each. The last line there is room for carries whatever it could not show, so the cap is
// never silent.
func tallyLines(tallies []view.Tally, perLine, lines int) []string {
	if lines <= 0 {
		return nil
	}
	var out []string
	for i := 0; i < len(tallies) && len(out) < lines; i += perLine {
		end := min(i+perLine, len(tallies))
		parts := make([]string, 0, perLine)
		for _, t := range tallies[i:end] {
			parts = append(parts, fmt.Sprintf("%s %d", t.Name, t.Count))
		}
		line := strings.Join(parts, " · ")
		if len(out) == lines-1 && end < len(tallies) {
			line += fmt.Sprintf(" · +%d more", len(tallies)-end)
		}
		out = append(out, line)
	}
	return out
}

// docDirLines is the knowledge base by top-level directory as the board draws it. Computed once from
// the paths and kept, because the paths are a disk read and the board does not show them.
func docDirLines(paths []string, lines int) []boardLine {
	var out []boardLine
	for _, line := range tallyLines(view.DocumentDirs(paths), docDirsPerLine, lines) {
		out = append(out, boardLine{Note: line, Tone: toneDim})
	}
	return out
}

// gauge draws a ratio. Filled from the left, so it reads the way every other bar does.
func gauge(used, budget, width int) string {
	if budget <= 0 || width <= 0 {
		return ""
	}
	full := min(used*width/budget, width)
	return strings.Repeat("█", full) + strings.Repeat("░", width-full)
}

// bytesShort renders a byte count the way a person says it.
func bytesShort(n int) string {
	if n < 1024 {
		return fmt.Sprintf("%dB", n)
	}
	return fmt.Sprintf("%.1fK", float64(n)/1024)
}

// problemSummary titles the verdict box by counting the two kinds apart: a failure is something
// broken, an errand is something a person can go and do. It takes the list rather than rebuilding
// it, for the same reason page does.
func problemSummary(probs []problem) string {
	bad, errands := 0, 0
	for _, p := range probs {
		if p.Bad {
			bad++
		} else {
			errands++
		}
	}
	parts := make([]string, 0, 2)
	if bad > 0 {
		parts = append(parts, plural(bad, "problem"))
	}
	if errands > 0 {
		parts = append(parts, plural(errands, "errand"))
	}
	return " " + strings.Join(parts, " · ") + " "
}

func plural(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, noun)
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
