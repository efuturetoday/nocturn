package voice_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/internal/speaker"
	"github.com/efuturetoday/nocturn/internal/voice"
)

func TestWhoAmI(t *testing.T) {
	tool, err := voice.WhoAmI()
	if err != nil {
		t.Fatal(err)
	}

	t.Run("reports the speaker", func(t *testing.T) {
		ctx := speaker.NewContext(context.Background(), func() speaker.Identity {
			return speaker.Identity{Name: "oliver", Confidence: 0.71}
		})
		out, err := tool.Call(ctx, "{}")
		if err != nil {
			t.Fatal(err)
		}
		var got speaker.Identity
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("%q is not valid JSON: %v", out, err)
		}
		if got.Name != "oliver" {
			t.Errorf("reported %q, want oliver", got.Name)
		}
	})

	t.Run("an unknown speaker is an empty name", func(t *testing.T) {
		// Not an error and not a guess: the model is told it does not know, which is what its
		// description tells it to expect.
		out, err := tool.Call(context.Background(), "{}")
		if err != nil {
			t.Fatal(err)
		}
		var got speaker.Identity
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatal(err)
		}
		if got.Known() {
			t.Errorf("reported %q with no speaker installed", got.Name)
		}
	})

	t.Run("the description warns against guessing", func(t *testing.T) {
		// The tool cannot stop a model inventing a name; its description is the only lever, so the
		// warning has to actually be in there.
		if d := tool.Spec().Description; !strings.Contains(d, "not recognised") || !strings.Contains(d, "not guess") {
			t.Errorf("description does not tell the model what an empty name means: %q", d)
		}
	})
}
