package tui

// sectionID is both the identity of a section and the digit that opens it. sectionBoard is the board
// itself, which is why it is zero: no digit opens it, Escape returns to it.
type sectionID uint8

const (
	sectionBoard sectionID = iota
	sectionAgents
	sectionMCP
	sectionExtensions
	sectionTools
	sectionKnowledge
	sectionMemory
	sectionSecrets
	sectionPermissions
	sectionCount
)

// boardOrder is where each section sits on the board, read across the rows. Fixed slots are the
// point: an empty section still holds its place, so where a thing lives is learned once.
var boardOrder = [...]sectionID{
	sectionAgents, sectionTools,
	sectionMCP, sectionKnowledge,
	sectionExtensions, sectionMemory,
	sectionSecrets, sectionPermissions,
}

// Filterable reports whether this page offers `/`. The unbounded lists do; the rest are short
// enough that a filter would be a key that never earns its place — and the hint line must not offer
// what the page does not have.
func (s sectionID) Filterable() bool {
	return s == sectionTools || s == sectionKnowledge || s == sectionMemory || s == sectionPermissions
}

func (s sectionID) Title() string {
	switch s {
	case sectionAgents:
		return "agents"
	case sectionMCP:
		return "mcp"
	case sectionExtensions:
		return "extensions"
	case sectionTools:
		return "tools"
	case sectionKnowledge:
		return "knowledge"
	case sectionMemory:
		return "memory"
	case sectionSecrets:
		return "secrets"
	case sectionPermissions:
		return "permissions"
	default:
		return "workspace"
	}
}

// tone is what a line MEANS, which decides how it is drawn. Four weights instead of one is the
// whole difference between a board that is scanned and a board that is read.
type tone uint8

const (
	toneNormal tone = iota
	toneDim
	toneGood
	toneWarn
	toneBad
)

// boardLine is one body line under a section header: a name in a sized column, and the rest dim
// beside it. Two aligned columns, so the eye can run down either.
type boardLine struct {
	Name string
	Note string
	Tone tone
	// Bar is a pre-drawn gauge, used where a RATIO is the fact — memory against the prompt budget.
	// Drawn in Go rather than by a <progress> element because it sits inline with text.
	Bar string
}

// boardSection is one box on the board.
type boardSection struct {
	ID    sectionID
	Count string // the metric, on the right of the header
	Body  []boardLine
}

// problem is something that was configured and is not working. It is the only thing on the board
// that gets the full page width, because its reason is the one string the view exists to deliver.
type problem struct {
	Bad    bool // a failure, as opposed to an errand somebody can run
	Name   string
	State  string
	Where  string
	Reason []string // already wrapped; capped on the board, whole on the page
	Goto   sectionID
}

// pageBlock is one entry on a section's own page: a heading, its facts, and prose that is wrapped
// and never truncated.
type pageBlock struct {
	Icon  string
	Tone  tone
	Name  string
	State string
	Meta  string
	Body  []string
	Extra string
}

// gridCell is one item of a long flat list, laid two or three to a row.
type gridCell struct {
	Left  string
	Right string
}

// subPage is a section shown whole.
type subPage struct {
	Summary string
	Blocks  []pageBlock
	Grid    []gridCell
	// Columns is how many cells share a row. Names differ in length between pages, so this is per
	// page rather than a constant.
	Columns int
}
