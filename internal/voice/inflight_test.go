package voice

import (
	"context"
	"slices"
	"testing"
)

func TestInflight(t *testing.T) {
	tests := []struct {
		name          string
		start         []string
		finish        []string // before the withdrawal
		withdraw      []string
		wantHit       []string
		wantRunning   int
		wantCancelled []string
	}{
		{
			name:          "a running call is withdrawn and cancelled",
			start:         []string{"a", "b"},
			withdraw:      []string{"a"},
			wantHit:       []string{"a"},
			wantRunning:   1,
			wantCancelled: []string{"a"},
		},
		{
			name:        "an unknown id is not reported",
			start:       []string{"a"},
			withdraw:    []string{"x"},
			wantRunning: 1,
		},
		{
			name:          "several at once are reported in the order asked",
			start:         []string{"a", "b", "c"},
			withdraw:      []string{"c", "x", "a"},
			wantHit:       []string{"c", "a"},
			wantRunning:   1,
			wantCancelled: []string{"a", "c"},
		},
		{
			name:          "a finished call cannot be withdrawn, and its context is released",
			start:         []string{"a"},
			finish:        []string{"a"},
			withdraw:      []string{"a"},
			wantCancelled: []string{"a"},
		},
		{
			name:     "nothing running",
			withdraw: []string{"a"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var f inflight
			ctxs := map[string]context.Context{}
			for _, id := range tt.start {
				ctxs[id] = f.start(t.Context(), id)
			}
			for _, id := range tt.finish {
				f.finish(id)
			}
			if hit := f.cancel(tt.withdraw); !slices.Equal(hit, tt.wantHit) {
				t.Errorf("cancel = %q, want %q", hit, tt.wantHit)
			}
			if got := f.running(); got != tt.wantRunning {
				t.Errorf("running = %d, want %d", got, tt.wantRunning)
			}
			for id, ctx := range ctxs {
				if want := slices.Contains(tt.wantCancelled, id); (ctx.Err() != nil) != want {
					t.Errorf("call %q cancelled = %v, want %v", id, ctx.Err() != nil, want)
				}
			}
		})
	}
}

// A call that was withdrawn still releases itself when its goroutine returns. That must be harmless,
// and must not release a registration it no longer owns.
func TestInflight_FinishAfterWithdrawIsHarmless(t *testing.T) {
	var f inflight
	f.start(t.Context(), "a")
	f.cancel([]string{"a"})
	f.finish("a")
	if got := f.running(); got != 0 {
		t.Errorf("running = %d, want 0", got)
	}
}
