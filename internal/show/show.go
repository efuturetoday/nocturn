// Package show is the tools that put a block into the transcript instead of text into the model's
// context: show_chart (a Vega-Lite spec), show_table (columns and rows, or CSV), show_diagram
// (Mermaid source) and show_html (a self-contained page). Each validates what the model wrote, hands
// the person the block through agentkit.Show, and answers the model with one line, or with what to
// fix (ADR-33).
//
// A block is untrusted model output, and the checks here are its first fence, not its last: what
// draws it (the app) renders charts and diagrams with its own libraries and a page in a sandboxed
// frame with no network. What is refused here is what the app would refuse anyway, said early
// enough for the model to correct it: data that would be fetched, links that would act, directives
// that would restyle a diagram, and anything over its size.
//
// The tools reach nothing outside the transcript, so they are decided by their names (allowed in a
// chat); their sizes are Limits.
package show

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/efuturetoday/nocturn/agentkit"
)

// kind is one kind of block: the tool that shows it and how that tool is built (the Block.Kind it
// shows is the tool's own constant). Each lives in a file
// of its own (chart.go, table.go, diagram.go, html.go) and is a line in registry; nothing else in
// nocturn names a kind. The app draws a block by its kind through a registry of its own
// (shared/blocks/registry.ts), so a new kind is a file and a line on each side.
type kind struct {
	tool  string // the tool's name, as the model calls it
	build func(Limits) (agentkit.Tool, error)
}

// registry is every kind of block there is, in the order the tools are listed.
var registry = []kind{chart, table, diagram, page}

// Names is the show tools' names, in registry order: what the permission tree knows them by.
func Names() []string {
	out := make([]string, len(registry))
	for i, k := range registry {
		out[i] = k.tool
	}
	return out
}

// Limits is how large one block may be. The zero value shows nothing: Tools refuses it, so a
// forgotten setting never means "unbounded".
type Limits struct {
	// MaxBytes is the most one block's body may hold, every kind alike.
	MaxBytes int
	// MaxRows is the most rows a table may have.
	MaxRows int
}

// The defaults: a chart with a few thousand points, a page with its script, a table a phone can
// still scroll through.
const (
	DefaultMaxBytes = 256 << 10
	DefaultMaxRows  = 500
)

// DefaultLimits is what an unset NOCTURN_SHOW_* means.
var DefaultLimits = Limits{MaxBytes: DefaultMaxBytes, MaxRows: DefaultMaxRows}

// Fixed bounds that are not settings: what a title is, what a phone can lay out, and the most Mermaid
// itself parses (its maxTextSize).
const (
	maxTitle      = 120
	maxColumns    = 40
	maxCell       = 2000
	maxMermaidLen = 50_000
)

// errNotShown answers a call made where nobody would see the block: a tool called outside
// agentkit.ToolSet.Call, which is what carries a call's blocks to its ToolEnd.
var errNotShown = errors.New("nothing here shows blocks: describe the result in words instead")

// Tools builds the four show tools under l. Each brings the family's note for the system prompt
// (agentkit.PromptNoter), so a prompt that offers them says how visual output is given.
func Tools(l Limits) ([]agentkit.Tool, error) {
	if l.MaxBytes <= 0 || l.MaxRows <= 0 {
		return nil, fmt.Errorf("show: limits %+v: every limit must be positive", l)
	}
	out := make([]agentkit.Tool, 0, len(registry))
	for _, k := range registry {
		t, err := k.build(l)
		if err != nil {
			return nil, fmt.Errorf("show: %s: %w", k.tool, err)
		}
		out = append(out, noted{t})
	}
	return out, nil
}

// noted is a show tool with the family's prompt note.
type noted struct{ agentkit.Tool }

var _ agentkit.PromptNoter = noted{}

// PromptNote is what a model offered the show tools is told once, in its system prompt: a model that
// writes an SVG or a chart's source into its answer shows the person text, however good the picture.
func (noted) PromptNote() string { return promptNote }

// promptNote names the tools from the registry, so a new kind is in it without a word here.
var promptNote = "<show>\nVisual output (a chart, a table, a diagram, an HTML preview) reaches the person only " +
	"through the show tools: " + strings.Join(Names(), ", ") + ". Never write SVG, HTML, Vega-Lite or Mermaid " +
	"source, or an ASCII chart, as text in your answer, and do not draw one with a script: the person would see " +
	"code. To change a block already shown, call a show tool again with replaces set to the block's id.\n</show>"

// common is what every show tool takes beside its body: a title, and the block it is a new version
// of. Each tool's arguments embed it, so a kind is never asked how versions work.
type common struct {
	Title    string `json:"title"`
	Replaces string `json:"replaces"`
}

// block checks the common arguments and returns the block of kind k they make, its body still empty.
func (c common) block(k string) (agentkit.Block, error) {
	title, err := checkTitle(c.Title)
	if err != nil {
		return agentkit.Block{}, err
	}
	replaces := strings.TrimSpace(c.Replaces)
	if replaces != "" && !isID(replaces) {
		return agentkit.Block{}, fmt.Errorf("replaces: %q is not a block's id; give the id a confirmation named "+
			"(%d letters and digits, like k3f9qa), or leave replaces out for a new block", replaces, idLen)
	}
	return agentkit.Block{Kind: k, Title: title, Replaces: replaces}, nil
}

// commonProps are every tool's optional title and replaces.
func commonProps() []agentkit.Field {
	return []agentkit.Field{
		agentkit.Prop("title", agentkit.String("A short title shown above the block (optional, one line).")),
		agentkit.Prop("replaces", agentkit.String("The id of a block shown earlier in this chat that this one is a new "+
			"version of (optional; the confirmation that showed it named the id).")),
	}
}

// shownNote is how every tool ends its description: what the result is, what not to do after, and
// how a block shown before is changed.
const shownNote = " The person sees the block in the chat; the result is only a confirmation with the block's id. " +
	"Do not repeat the block's data in your answer — say what it shows. To change a block already shown " +
	"(another form, other data, a fix), show the whole new version with replaces set to its id: the app " +
	"puts it in the old one's place and keeps the earlier versions behind it. A version may be of another kind."

// idLen is how long a block's id is: six of base32's 32 characters, a billion ids, read and copied
// by a model without a slip.
const idLen = 6

// newID is a fresh block id. Random rather than counted, because a show tool sees no chat: it only
// has to differ from the ids of the blocks one chat holds.
func newID() string {
	return strings.ToLower(rand.Text()[:idLen])
}

// isID reports whether s has the shape newID gives an id.
func isID(s string) bool {
	if len(s) != idLen {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < '2' || r > '7') {
			return false
		}
	}
	return true
}

// checkTitle validates a title and returns it trimmed.
func checkTitle(t string) (string, error) {
	t = strings.TrimSpace(t)
	if strings.ContainsAny(t, "\r\n") {
		return "", errors.New("title: one line only")
	}
	if n := utf8.RuneCountInString(t); n > maxTitle {
		return "", fmt.Errorf("title: %d characters, at most %d", n, maxTitle)
	}
	return t, nil
}

// checkSize refuses a body over the limit, naming both sizes so the model knows how much to cut.
func checkSize(what string, n, limit int) error {
	if n > limit {
		return fmt.Errorf("%s is %s, at most %s: show less (aggregate, sample or split it)", what, size(n), size(limit))
	}
	return nil
}

// size is a byte count as a person reads it.
func size(n int) string {
	if n < 1024 {
		return fmt.Sprintf("%d bytes", n)
	}
	return fmt.Sprintf("%.1f KB", float64(n)/1024)
}

// present gives b its id, hands it to the person and returns the model's confirmation. It names the
// id, which is how the model refers to the block when it shows a new version, and says the block is
// already on the person's screen, so the model does not write it out again as text.
func present(ctx context.Context, b agentkit.Block, note string) (string, error) {
	b.ID = newID()
	if !agentkit.Show(ctx, b) {
		return "", errNotShown
	}
	what := b.Kind
	if b.Title != "" {
		what += fmt.Sprintf(" %q", b.Title)
	}
	out := fmt.Sprintf("Shown to the person as block %s: %s (%s)", b.ID, what, size(len(b.Body)))
	if b.Replaces != "" {
		out += ", a new version of block " + b.Replaces
	}
	if note != "" {
		out += ". " + note
	}
	return out + ". It is on their screen: do not repeat its data or source as text; say in a sentence what it shows.", nil
}

// decode reads a tool's arguments into v, refusing unknown fields so a misspelt one is named rather
// than ignored.
func decode(args string, v any) error {
	dec := json.NewDecoder(strings.NewReader(args))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("arguments: %w", err)
	}
	return nil
}
