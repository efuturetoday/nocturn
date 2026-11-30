package agentkit

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestStopReason(t *testing.T) {
	tests := []struct {
		err  error
		want string
	}{
		{nil, "answer"},
		{ErrMaxSteps, "max_steps"},
		{ErrTokenLimit, "token_limit"},
		{ErrMaxDepth, "max_depth"},
		{ErrMaxSpawns, "max_spawns"},
		{ErrTurnTimeout, "timeout"},
		{context.DeadlineExceeded, "timeout"},
		{context.Canceled, "canceled"},
		{fmt.Errorf("agentkit: model call: %w", context.Canceled), "canceled"},
		{errors.New("provider down"), "error"},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprint(tt.err), func(t *testing.T) {
			if got := stopReason(tt.err); got != tt.want {
				t.Fatalf("stopReason(%v) = %q, want %q", tt.err, got, tt.want)
			}
		})
	}
}
