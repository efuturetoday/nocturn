package agentkit

import (
	"context"
	"errors"
	"testing"
)

// lenTokenizer counts one token per byte and refuses the text "boom".
type lenTokenizer struct{}

func (lenTokenizer) Count(text string) (int, error) {
	if text == "boom" {
		return 0, errors.New("tokenizer boom")
	}
	return len(text), nil
}

func TestAgentLoop_Estimate(t *testing.T) {
	calls := []ToolCall{{ID: "1", Tool: "t", Args: "{}"}}
	tests := []struct {
		name string
		conv []Message
		step Step
		want TokenCount
	}{
		{"nothing to count", nil, Step{}, TokenCount{}},
		{"conversation is the prompt", []Message{{Role: RoleUser, Content: "abc"}}, Step{},
			TokenCount{Prompt: 3, Total: 3}},
		{"tool-call args in the conversation count as prompt",
			[]Message{{Role: RoleAssistant, Content: "ab", ToolCalls: calls}}, Step{},
			TokenCount{Prompt: 4, Total: 4}},
		{"answer and call args are the completion", nil, Step{Answer: "hello", ToolCalls: calls},
			TokenCount{Completion: 7, Total: 7}},
		{"a refused piece counts as zero",
			[]Message{{Role: RoleUser, Content: "boom"}, {Role: RoleUser, Content: "ok"}}, Step{Answer: "boom"},
			TokenCount{Prompt: 2, Total: 2}},
	}
	l := agentLoop{tokenizer: lenTokenizer{}, log: NopLogger()}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := l.estimate(context.Background(), tt.conv, tt.step); got != tt.want {
				t.Fatalf("estimate = %+v, want %+v", got, tt.want)
			}
		})
	}
}
