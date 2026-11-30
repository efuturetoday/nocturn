package speaker_test

import (
	"context"
	"testing"

	"github.com/efuturetoday/nocturn/internal/speaker"
)

// Every path with no microphone behind it lands here — a typed chat, an agent run, a test — so the
// zero value has to mean "unknown" rather than being a case each caller checks for separately.
func TestFromContextWithoutASpeaker(t *testing.T) {
	if got := speaker.FromContext(context.Background()); got.Known() {
		t.Errorf("an untouched context reported %q", got.Name)
	}
}

// The identity is CONSULTED, not captured: recognition keeps running while a conversation does, and
// a tool called two minutes in should get who is speaking now.
func TestFromContextFollowsChanges(t *testing.T) {
	current := speaker.Identity{Name: "oliver", Confidence: 0.7}
	ctx := speaker.NewContext(context.Background(), func() speaker.Identity { return current })

	if got := speaker.FromContext(ctx); got.Name != "oliver" {
		t.Fatalf("got %q, want oliver", got.Name)
	}
	current = speaker.Identity{Name: "anna", Confidence: 0.8}
	if got := speaker.FromContext(ctx); got.Name != "anna" {
		t.Errorf("got %q after the speaker changed, want anna", got.Name)
	}
}

func TestNewContextWithNil(t *testing.T) {
	ctx := speaker.NewContext(context.Background(), nil)
	if got := speaker.FromContext(ctx); got.Known() {
		t.Errorf("a nil resolver produced %q", got.Name)
	}
}
