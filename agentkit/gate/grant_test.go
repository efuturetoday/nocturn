package gate

// White-box (package gate): the set-dedup case asserts the internal map does not grow, which is not
// observable through the public API. The remaining cases exercise the public Grants contract.

import (
	"context"
	"sync"
	"testing"
)

var ctx = context.Background()

// A remembered grant covers a matching action; remembering the same grant again is idempotent — the
// backing set does not grow (it is keyed by the Grant value).
func TestMemGrants_AllowedAndRemember(t *testing.T) {
	m := NewMemGrants()
	g := Grant{Kind: "net", Target: "example.com"}
	a := Action{Kind: "net", Target: "example.com"}

	if m.Allowed(ctx, a) {
		t.Fatal("fresh store already allows the action")
	}
	_ = m.Remember(ctx, Action{}, g, RecallSession)
	if !m.Allowed(ctx, a) {
		t.Fatal("action not allowed after Remember")
	}

	// Repeated Remember of the same grant must not accumulate.
	_ = m.Remember(ctx, Action{}, g, RecallAlways)
	_ = m.Remember(ctx, Action{}, g, RecallSession)
	if n := len(m.set); n != 1 {
		t.Fatalf("set grew to %d after repeated Remember of one grant, want 1", n)
	}
}

// A grant with Kind "*" covers any Kind (Kind matching is structural and done by gate itself).
func TestMemGrants_KindWildcard(t *testing.T) {
	m := NewMemGrants(Grant{Kind: "*", Target: "example.com"})
	if !m.Allowed(ctx, Action{Kind: "net", Target: "example.com"}) {
		t.Fatal("wildcard-Kind grant did not cover net action")
	}
	if !m.Allowed(ctx, Action{Kind: "dns", Target: "example.com"}) {
		t.Fatal("wildcard-Kind grant did not cover dns action")
	}
	if m.Allowed(ctx, Action{Kind: "net", Target: "other.com"}) {
		t.Fatal("wildcard-Kind grant wrongly covered a different Target")
	}
}

// A grant's target covers itself and nothing else, "*" excepted: MemGrants knows no host or path
// semantics.
func TestMemGrants_ExactTargets(t *testing.T) {
	m := NewMemGrants(Grant{Kind: "net", Target: "example.com"})
	if !m.Allowed(ctx, Action{Kind: "net", Target: "example.com"}) {
		t.Fatal("an equal target is not covered")
	}
	if m.Allowed(ctx, Action{Kind: "net", Target: "example.org"}) {
		t.Fatal("an unequal target is covered")
	}
	if NewMemGrants(Grant{Kind: "net", Target: "*.example.com"}).Allowed(ctx, Action{Kind: "net", Target: "api.example.com"}) {
		t.Fatal("a *.-pattern covered a subdomain: MemGrants has no host semantics")
	}
	if !NewMemGrants(Grant{Kind: "*", Target: "*"}).Allowed(ctx, Action{Kind: "net", Target: "x"}) {
		t.Fatal("* does not cover everything")
	}
}

// Concurrent Remember and Allowed are race-free (run under -race).
func TestMemGrants_ConcurrentRememberAllowed_NoRace(t *testing.T) {
	m := NewMemGrants()
	a := Action{Kind: "net", Target: "example.com"}

	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() { _ = m.Remember(ctx, Action{}, Grant{Kind: "net", Target: "example.com"}, RecallSession) })
		wg.Go(func() { _ = m.Allowed(ctx, a) })
	}
	wg.Wait()

	if !m.Allowed(ctx, a) {
		t.Fatal("action not allowed after concurrent Remembers")
	}
	if n := len(m.set); n != 1 {
		t.Fatalf("set holds %d grants after concurrent identical Remembers, want 1", n)
	}
}
