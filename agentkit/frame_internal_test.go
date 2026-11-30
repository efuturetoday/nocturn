package agentkit

import (
	"context"
	"testing"
)

// Same-package coverage for the ctx-carried call-id / frame plumbing.

func TestNextCallID_NoCounter_ReturnsZero(t *testing.T) {
	if got := nextCallID(context.Background()); got != 0 {
		t.Fatalf("nextCallID(bg) = %d, want 0 (no counter installed)", got)
	}
}

func TestWithCounter_InheritIfPresent(t *testing.T) {
	ctx1 := withCounter(context.Background())
	c1 := ctx1.Value(counterKey{})
	ctx2 := withCounter(ctx1) // already present → same counter, not a fresh one
	c2 := ctx2.Value(counterKey{})
	if c1 != c2 {
		t.Fatal("withCounter installed a fresh counter, want the inherited one")
	}
	// Ids stay globally unique across the tree: the shared counter increments monotonically.
	if got := nextCallID(ctx1); got != 1 {
		t.Fatalf("first id = %d, want 1", got)
	}
	if got := nextCallID(ctx2); got != 2 {
		t.Fatalf("second id (via inherited ctx) = %d, want 2", got)
	}
}

func TestCallArgs_CarriedByTheCall(t *testing.T) {
	if got := CallArgs(context.Background()); got != "" {
		t.Fatalf("CallArgs(bg) = %q, want empty outside any call", got)
	}
	if got := CallArgs(withArgs(context.Background(), `{"url":"x"}`)); got != `{"url":"x"}` {
		t.Fatalf("CallArgs = %q", got)
	}
}
