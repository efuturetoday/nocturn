package gate_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
)

// recordTool is a minimal agentkit.Tool that records whether its Call ran — enough to prove a gate
// blocked (or allowed) the underlying tool.
type recordTool struct {
	name string

	mu     sync.Mutex
	called int
}

func (r *recordTool) Spec() agentkit.ToolSpec { return agentkit.ToolSpec{Name: r.name} }

func (r *recordTool) Call(_ context.Context, _ string) (string, error) {
	r.mu.Lock()
	r.called++
	r.mu.Unlock()
	return "ran:" + r.name, nil
}

func (r *recordTool) callCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.called
}

// Wrap gates a tool on its own name: a Deny policy for that Kind blocks the call before the underlying
// tool runs.
func TestWrap_GatesOnToolName(t *testing.T) {
	inner := &recordTool{name: "delete"}
	wrapped := gate.Wrap(inner)

	ctx := gate.With(context.Background(), policyReturning(gate.Denied()), gate.NewMemGrants(), nil)
	_, err := wrapped.Call(ctx, "{}")
	if !errors.Is(err, gate.ErrDenied) {
		t.Fatalf("wrapped Call = %v, want ErrDenied", err)
	}
	if n := inner.callCount(); n != 0 {
		t.Fatalf("underlying tool ran %d times when denied, want 0", n)
	}
}

// When the gate allows the action, the wrapper transparently runs the underlying tool and returns its
// result.
func TestWrap_Allowed_CallsUnderlying(t *testing.T) {
	inner := &recordTool{name: "notify"}
	wrapped := gate.Wrap(inner)

	ctx := gate.With(context.Background(), policyReturning(gate.Allowed()), gate.NewMemGrants(), nil)
	out, err := wrapped.Call(ctx, "{}")
	if err != nil {
		t.Fatalf("wrapped Call = %v, want nil", err)
	}
	if out != "ran:notify" {
		t.Fatalf("result %q, want %q", out, "ran:notify")
	}
	if n := inner.callCount(); n != 1 {
		t.Fatalf("underlying tool ran %d times, want 1", n)
	}
}

// With gates every ToolSet.Call on the tool's name through agentkit's CallGuard, with no wrapping:
// under a Deny policy no tool of a plain, unwrapped set runs.
func TestWith_GatesToolSetCallsByName(t *testing.T) {
	notify := &recordTool{name: "notify"}
	del := &recordTool{name: "delete"}
	set := agentkit.ToolSet{"notify": notify, "delete": del}

	ctx := gate.With(context.Background(), policyReturning(gate.Denied()), gate.NewMemGrants(), nil)
	for name := range set {
		if _, err := set.Call(ctx, name, "{}"); !errors.Is(err, gate.ErrDeniedPolicy) {
			t.Fatalf("ToolSet.Call(%q) = %v, want ErrDeniedPolicy", name, err)
		}
	}
	if notify.callCount() != 0 || del.callCount() != 0 {
		t.Fatalf("tools ran under Deny: notify=%d delete=%d, want 0/0", notify.callCount(), del.callCount())
	}
}

// The name check is per call and per name: a policy that denies one Kind leaves the other tools of
// the same set running.
func TestWith_NameCheckIsPerTool(t *testing.T) {
	notify := &recordTool{name: "notify"}
	del := &recordTool{name: "delete"}
	set := agentkit.ToolSet{"notify": notify, "delete": del}
	policy := gate.PolicyFunc(func(_ context.Context, a gate.Action) gate.Ruling {
		if a.Kind == "delete" {
			return gate.Denied()
		}
		return gate.Allowed()
	})
	ctx := gate.With(context.Background(), policy, gate.NewMemGrants(), nil)

	if _, err := set.Call(ctx, "notify", "{}"); err != nil {
		t.Fatalf("notify = %v, want nil", err)
	}
	if _, err := set.Call(ctx, "delete", "{}"); !errors.Is(err, gate.ErrDenied) {
		t.Fatalf("delete = %v, want ErrDenied", err)
	}
	if notify.callCount() != 1 || del.callCount() != 0 {
		t.Fatalf("notify=%d delete=%d, want 1/0", notify.callCount(), del.callCount())
	}
}
