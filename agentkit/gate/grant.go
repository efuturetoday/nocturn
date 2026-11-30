package gate

import (
	"context"
	"slices"
	"strings"
	"sync"
)

// Grant is a remembered approval — a (Kind, Target) pattern a human has allowed. What a Target
// pattern MEANS is the store's and the policy's to decide, not this library's.
type Grant struct {
	Kind   string `json:"kind"`
	Target string `json:"target"`
}

// Grants stores remembered approvals. Allowed reports whether an action is covered by any grant, by
// the store's own target semantics; Remember records the answer a human
// gave to action a — the grant g, the exact action or a wider one, at the given Recall
// (RecallSession = for a while, RecallAlways = keep durably; Check never calls Remember with
// RecallNever). Both get the ctx the action was checked under, so a store may keep answers apart by
// whom the work was for. A Remember that fails is logged by Check; the call it answered still runs.
//
// A durable implementation is the consumer's; MemGrants is the in-memory default.
type Grants interface {
	Allowed(ctx context.Context, a Action) bool
	Remember(ctx context.Context, a Action, g Grant, recall Recall) error
}

// MemGrants is an in-memory Grants: a grant's Kind and Target each cover their own value, and "*"
// covers any. It has no durable backing, so Always is remembered only for the
// life of the process. The grants are a set, so repeated approvals don't accumulate. Safe for
// concurrent use.
type MemGrants struct {
	mu  sync.Mutex
	set map[Grant]struct{}
}

// NewMemGrants builds an in-memory grant set, optionally seeded with standing grants.
func NewMemGrants(seed ...Grant) *MemGrants {
	m := &MemGrants{set: make(map[Grant]struct{}, len(seed))}
	for _, g := range seed {
		m.set[g] = struct{}{}
	}
	return m
}

// Allowed reports whether a grant covers a.
func (m *MemGrants) Allowed(_ context.Context, a Action) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for g := range m.set {
		if matches(g.Kind, a.Kind) && matches(g.Target, a.Target) {
			return true
		}
	}
	return false
}

func matches(pattern, value string) bool { return pattern == "*" || pattern == value }

// Remember records g. In-memory, everything lasts the process; the Recall (for a while vs durable)
// matters only to a durable store.
func (m *MemGrants) Remember(_ context.Context, _ Action, g Grant, _ Recall) error {
	m.mu.Lock()
	m.set[g] = struct{}{}
	m.mu.Unlock()
	return nil
}

// All returns the standing grants, sorted, so a consumer can SHOW them.
//
// A remembered approval is authority that outlives the moment it was given, and one nobody can see is
// one nobody revokes.
func (m *MemGrants) All() []Grant {
	m.mu.Lock()
	out := make([]Grant, 0, len(m.set))
	for g := range m.set {
		out = append(out, g)
	}
	m.mu.Unlock()

	slices.SortFunc(out, func(a, b Grant) int {
		if c := strings.Compare(a.Kind, b.Kind); c != 0 {
			return c
		}
		return strings.Compare(a.Target, b.Target)
	})
	return out
}

// Forget drops a grant, reporting whether it was there. A remembered approval outlives the thing it
// was granted for, so a consumer that removes what prompted the question drops the answer with it.
func (m *MemGrants) Forget(g Grant) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, had := m.set[g]
	delete(m.set, g)
	return had
}

var _ Grants = (*MemGrants)(nil)
