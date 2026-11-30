package wake_test

import (
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/efuturetoday/nocturn/agentkit"
)

// fakeSessions is the wake tool's Sessions seam: it records every id Open is asked for and returns a
// pre-registered session (or nil, to model an unresolvable/reaped chat).
type fakeSessions struct {
	mu      sync.Mutex
	opened  []string
	session *agentkit.Session
}

func (f *fakeSessions) Open(id string) *agentkit.Session {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opened = append(f.opened, id)
	return f.session
}

func (f *fakeSessions) openedIDs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.opened...)
}

// recordLLM is a minimal agentkit.LLM that records the last user-message content it was asked to
// answer and always returns a final answer — enough to observe that a session actually ran a turn
// (its Submit reached the loop) without pulling in a real model.
type recordLLM struct {
	mu   sync.Mutex
	seen chan string
}

func newRecordLLM() *recordLLM { return &recordLLM{seen: make(chan string, 4)} }

func (l *recordLLM) Next(_ context.Context, conv []agentkit.Message, _ []agentkit.ToolSpec) (agentkit.Step, error) {
	var last string
	for _, c := range slices.Backward(conv) {
		if c.Role == agentkit.RoleUser {
			if c.Content != "" || !strings.HasPrefix(c.ContextLabel, "Woken · ") {
				last = "a wake's note is its context, said by nobody; got " + c.Content + " / " + c.ContextLabel
				break
			}
			last, _ = c.Shown()
			break
		}
	}
	select {
	case l.seen <- last:
	default:
	}
	return agentkit.Step{Answer: "done"}, nil
}
