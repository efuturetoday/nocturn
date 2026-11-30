package agentkit

import (
	"context"
	"sync"
)

// Block is something a tool shows the person instead of telling the model: a chart, a table, a
// diagram, a page. Kind is the consumer's word for what it is and Body its source in the form that
// kind names; agentkit gives neither a meaning. A block rides the ToolEnd of the call that showed it
// and never the model's conversation: the model reads the call's result, the person sees the block.
//
// ID names the block for as long as it is kept, and Replaces is the ID of an earlier block this one is
// a new version of, empty for a block of its own. agentkit gives them no meaning either: what shows a
// block sets them, what draws it groups by them.
type Block struct {
	ID       string `json:"id,omitempty"`
	Kind     string `json:"kind"`
	Title    string `json:"title,omitempty"`
	Body     string `json:"body"`
	Replaces string `json:"replaces,omitempty"`
}

type shownKey struct{}

// shown collects the blocks one tool call shows. A tool may show from goroutines of its own, so it
// is locked.
type shown struct {
	mu     sync.Mutex
	blocks []Block
}

func withShown(ctx context.Context) (context.Context, *shown) {
	s := &shown{}
	return context.WithValue(ctx, shownKey{}, s), s
}

func (s *shown) take() []Block {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.blocks
}

// Show hands b to whoever watches the tool call currently executing: ToolSet.Call puts it on that
// call's ToolEnd. It reports false outside a call, where nobody could see it, so a tool can say so
// instead of claiming it showed something. A call that fails shows nothing: its blocks are dropped.
func Show(ctx context.Context, b Block) bool {
	s, _ := ctx.Value(shownKey{}).(*shown)
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.blocks = append(s.blocks, b)
	return true
}
