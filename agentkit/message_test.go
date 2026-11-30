package agentkit_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
)

func TestMessage_JSONOmitempty(t *testing.T) {
	t.Run("plain message omits tool fields", func(t *testing.T) {
		b, err := json.Marshal(agentkit.Message{Role: agentkit.RoleUser, Content: "hi"})
		if err != nil {
			t.Fatalf("Marshal: %v", err)
		}
		s := string(b)
		for _, key := range []string{"toolCalls", "toolCallID", "durationMs"} {
			if strings.Contains(s, key) {
				t.Fatalf("plain message JSON %s contains %q, want it omitted", s, key)
			}
		}
	})

	t.Run("tool-result message carries id and duration", func(t *testing.T) {
		b, err := json.Marshal(agentkit.Message{
			Role: agentkit.RoleTool, ToolCallID: "c1", Content: "r", DurationMs: 42,
		})
		if err != nil {
			t.Fatalf("Marshal: %v", err)
		}
		s := string(b)
		for _, key := range []string{"toolCallID", "durationMs"} {
			if !strings.Contains(s, key) {
				t.Fatalf("tool-result JSON %s missing %q", s, key)
			}
		}
	})
}

func TestMessage_Shown_PutsTheContextBeforeTheWords(t *testing.T) {
	m := agentkit.Message{Role: agentkit.RoleUser, Content: "what goes in?", Context: "<item>Shakshuka</item>", ContextLabel: "Shakshuka"}
	if text, _ := m.Shown(); text != "<item>Shakshuka</item>\n\nwhat goes in?" {
		t.Fatalf("Shown = %q, want the context, a blank line, then the words", text)
	}
	if got := m.Said(); got != "what goes in?" {
		t.Fatalf("Said = %q, want the person's words alone", got)
	}
	started := agentkit.Message{Role: agentkit.RoleUser, Context: "Run now.", ContextLabel: "Started · by you"}
	if text, _ := started.Shown(); text != "Run now." {
		t.Fatalf("Shown of a context alone = %q, want the context as it is", text)
	}
	plain := agentkit.Message{Role: agentkit.RoleUser, Content: "hi"}
	if text, _ := plain.Shown(); text != "hi" {
		t.Fatalf("Shown without a context = %q, want the words as they are", text)
	}
}

func TestMessage_JSON_KeepsTheContextBesideTheContent(t *testing.T) {
	b, err := json.Marshal(agentkit.Message{Role: agentkit.RoleUser, Content: "q", Context: "c", ContextLabel: "L"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(b), `{"role":"user","content":"q","context":"c","contextLabel":"L"}`; got != want {
		t.Fatalf("JSON = %s, want %s", got, want)
	}
}
