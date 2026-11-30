package gemini_test

import (
	"context"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gemini"
)

func TestOpen_SeedsImagesAsInlineData(t *testing.T) {
	conv := []agentkit.Message{
		{Role: agentkit.RoleUser, Content: "what is this?", Images: []agentkit.Image{
			{MIME: "image/webp", Ref: "a", Data: []byte("WEBP")},
			{MIME: "image/png", Ref: "b"}, // not loaded: a note, never an empty blob
		}},
		{Role: agentkit.RoleAssistant, Content: "a bird"},
	}
	f, _ := open(t, conv, nil)
	f.nextSent(t) // setup

	turns := f.nextSent(t)["clientContent"].(map[string]any)["turns"].([]any)
	parts := turns[0].(map[string]any)["parts"].([]any)
	if len(parts) != 2 {
		t.Fatalf("user turn has %d parts, want text and one image", len(parts))
	}
	if text := parts[0].(map[string]any)["text"]; text != "what is this?\n"+agentkit.ImageNote {
		t.Errorf("text part = %v", text)
	}
	inline := parts[1].(map[string]any)["inlineData"].(map[string]any)
	if inline["mimeType"] != "image/webp" || inline["data"] != "V0VCUA==" {
		t.Errorf("inlineData = %v", inline)
	}
}

func TestOpen_EffortIsAThinkingBudget(t *testing.T) {
	tests := []struct {
		name   string
		opts   []gemini.Option
		budget any // nil = no thinkingConfig at all
	}{
		{"none set leaves the model's default", nil, nil},
		{"low", []gemini.Option{gemini.WithEffort(agentkit.EffortLow)}, float64(1024)},
		{"high", []gemini.Option{gemini.WithEffort(agentkit.EffortHigh)}, float64(24576)},
		{"a budget of its own", []gemini.Option{
			gemini.WithEffort(agentkit.EffortMedium),
			gemini.WithThinkingBudgets(map[agentkit.Effort]int{agentkit.EffortMedium: 512}),
		}, float64(512)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFake()
			f.in <- []byte(`{"setupComplete":{}}`)
			c := gemini.New(func(context.Context, string) (gemini.Transport, error) { return f, nil }, "k", "m", tt.opts...)
			sess, err := c.Open(t.Context(), nil, nil)
			if err != nil {
				t.Fatalf("Open: %v", err)
			}
			t.Cleanup(func() { sess.Close() })

			gen := f.nextSent(t)["setup"].(map[string]any)["generationConfig"].(map[string]any)
			cfg, ok := gen["thinkingConfig"].(map[string]any)
			if tt.budget == nil {
				if ok {
					t.Fatalf("thinkingConfig = %v, want none", cfg)
				}
				return
			}
			if !ok || cfg["thinkingBudget"] != tt.budget {
				t.Fatalf("thinkingConfig = %v, want budget %v", gen["thinkingConfig"], tt.budget)
			}
		})
	}
}

func TestOpen_SeedsARecordingAsInlineData(t *testing.T) {
	conv := []agentkit.Message{
		{Role: agentkit.RoleUser, Audio: &agentkit.Audio{MIME: "audio/wav", Ref: "a", DurationMs: 3000, Data: []byte("RIFF")}},
		{Role: agentkit.RoleAssistant, Content: "done"},
		{Role: agentkit.RoleUser, Audio: &agentkit.Audio{MIME: "audio/wav", Ref: "b", DurationMs: 65000}}, // not loaded
	}
	f, _ := open(t, conv, nil)
	f.nextSent(t) // setup

	turns := f.nextSent(t)["clientContent"].(map[string]any)["turns"].([]any)
	first := turns[0].(map[string]any)["parts"].([]any)
	if len(first) != 1 {
		t.Fatalf("spoken turn has %d parts, want the recording alone", len(first))
	}
	if inline := first[0].(map[string]any)["inlineData"].(map[string]any); inline["mimeType"] != "audio/wav" || inline["data"] != "UklGRg==" {
		t.Errorf("inlineData = %v", inline)
	}
	last := turns[2].(map[string]any)["parts"].([]any)
	if text := last[0].(map[string]any)["text"]; text != "[voice note, 1:05]" {
		t.Errorf("unloaded recording = %v, want its note", text)
	}
}

func TestOpen_SeedsAUserContextBeforeItsWords(t *testing.T) {
	conv := []agentkit.Message{
		{Role: agentkit.RoleUser, Content: "what goes in?", Context: "<item>Shakshuka</item>", ContextLabel: "Shakshuka"},
		{Role: agentkit.RoleAssistant, Content: "eggs"},
	}
	f, _ := open(t, conv, nil)
	f.nextSent(t) // setup

	turns := f.nextSent(t)["clientContent"].(map[string]any)["turns"].([]any)
	parts := turns[0].(map[string]any)["parts"].([]any)
	if text := parts[0].(map[string]any)["text"]; text != "<item>Shakshuka</item>\n\nwhat goes in?" {
		t.Errorf("text part = %v, want the context, a blank line, then the words", text)
	}
}
