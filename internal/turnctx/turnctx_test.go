package turnctx_test

import (
	"context"
	"testing"

	"github.com/efuturetoday/nocturn/internal/turnctx"
)

func TestChatID_RoundTrip(t *testing.T) {
	if got := turnctx.ChatID(turnctx.WithChatID(context.Background(), "abc")); got != "abc" {
		t.Fatalf("ChatID = %q, want abc", got)
	}
	if got := turnctx.ChatID(context.Background()); got != "" {
		t.Fatalf("bare ctx ChatID = %q, want empty", got)
	}
}

func TestDevice_RoundTrip(t *testing.T) {
	if got := turnctx.Device(turnctx.WithDevice(context.Background(), "hallway")); got != "hallway" {
		t.Fatalf("Device = %q, want hallway", got)
	}
	if got := turnctx.Device(context.Background()); got != "" {
		t.Fatalf("bare ctx Device = %q, want empty", got)
	}
}
