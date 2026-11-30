package serve

import (
	"encoding/json"
	"errors"
	"flag"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/tui/transcript"
	"github.com/efuturetoday/nocturn/internal/view"
)

// The terminal and the app fold one event stream into what they show, in two languages: Go's
// tui/transcript and the app's chat-model.ts (ADR-13). This test pins them to each other through the
// real wire. It folds a stream with the Go fold, encodes every event with the encoder the daemon sends
// with (chatEvent), and writes both into the app's fixture; the app's convergence.spec.ts folds the
// same frames and must arrive at the same view after every step.
//
//	go test ./internal/serve -run TestConvergence -update-convergence
var updateConvergence = flag.Bool("update-convergence", false, "rewrite the app's convergence fixture")

const convergenceFixture = "../../mobile/src/app/core/services/convergence.fixture.ts"

// convergenceStep is one step of the stream: a message the user sends (with the context it carries
// for the model, if any), or an event, and the view both folds must show after it.
type convergenceStep struct {
	User    string               `json:"user,omitempty"`
	Context *view.MessageContext `json:"context,omitempty"`
	Event   json.RawMessage      `json:"event,omitempty"`
	View    neutralView          `json:"view"`
}

// aboutMessage is a user message that carries a context: both folds show its label, never its text.
type aboutMessage struct {
	text, context, label string
}

// neutralView is what both folds are compared on: the parts the two clients render alike. Timings
// are left out (each side measures its own), and so is a sub-agent's live text, which only the
// terminal shows.
type neutralView struct {
	Running  bool             `json:"running"`
	Messages []neutralMessage `json:"messages"`
}

type neutralMessage struct {
	Role     string        `json:"role"`
	Content  string        `json:"content"`
	About    string        `json:"about"`
	Thinking string        `json:"thinking"`
	Error    string        `json:"error"`
	Pending  bool          `json:"pending"`
	Tools    []neutralTool `json:"tools"`
}

type neutralTool struct {
	Tool    string       `json:"tool"`
	Args    string       `json:"args"`
	Result  string       `json:"result"`
	Err     string       `json:"err"`
	Running bool         `json:"running"`
	Depth   int          `json:"depth"`
	Blocks  []view.Block `json:"blocks"`
}

func neutral(v transcript.View) neutralView {
	out := neutralView{Running: v.Running, Messages: []neutralMessage{}}
	for _, b := range v.Blocks {
		role := map[transcript.Role]string{transcript.User: "user", transcript.Assistant: "assistant", transcript.Notice: "notice"}[b.Role]
		m := neutralMessage{Role: role, Content: b.Text, About: b.About, Thinking: b.Think, Error: b.Err, Pending: b.Pending, Tools: []neutralTool{}}
		for _, t := range b.Tools {
			blocks := view.Blocks(t.Blocks)
			if blocks == nil {
				blocks = []view.Block{}
			}
			m.Tools = append(m.Tools, neutralTool{Tool: t.Name, Args: t.Args, Result: t.Result, Err: t.Err, Running: t.Running, Depth: t.Depth, Blocks: blocks})
		}
		out.Messages = append(out.Messages, m)
	}
	return out
}

// convergenceStream is a turn with reasoning, a plain tool call, a sub-agent whose own call fails,
// a call that shows a chart, one that shows a new version of it, and an answer streamed in two
// deltas; then a message about something, and a context with no label.
func convergenceStream() []any {
	ms := 3 * time.Millisecond
	return []any{
		"what's the weather?",
		agentkit.TurnStart{Frame: 0},
		agentkit.Thinking{Frame: 0, Text: "checking the forecast"},
		agentkit.ToolStart{Frame: 0, ID: 1, Tool: "http_read", Args: `{"url":"https://w.example"}`},
		agentkit.ToolEnd{Frame: 0, ID: 1, Tool: "http_read", Args: `{"url":"https://w.example"}`, Result: "sunny", Duration: ms},
		agentkit.ToolStart{Frame: 0, ID: 2, Tool: "helper", Args: `{"input":"look it up"}`},
		agentkit.Token{Frame: 2, Text: "inner text only the terminal shows"},
		agentkit.ToolStart{Frame: 2, ID: 3, Tool: "file_read", Args: `{"path":"notes.md"}`},
		agentkit.ToolEnd{Frame: 2, ID: 3, Tool: "file_read", Args: `{"path":"notes.md"}`, Err: errors.New("denied"), Duration: ms},
		agentkit.ToolEnd{Frame: 0, ID: 2, Tool: "helper", Args: `{"input":"look it up"}`, Result: "done", Duration: ms},
		agentkit.ToolStart{Frame: 0, ID: 4, Tool: "show_chart", Args: `{"spec":"{}"}`},
		agentkit.ToolEnd{Frame: 0, ID: 4, Tool: "show_chart", Args: `{"spec":"{}"}`, Result: "Shown to the person as block k3f9qa", Duration: ms,
			Blocks: []agentkit.Block{{ID: "k3f9qa", Kind: "chart", Title: "Sun", Body: `{"mark":"bar"}`}}},
		agentkit.ToolStart{Frame: 0, ID: 5, Tool: "show_table", Args: `{"replaces":"k3f9qa"}`},
		agentkit.ToolEnd{Frame: 0, ID: 5, Tool: "show_table", Args: `{"replaces":"k3f9qa"}`, Result: "Shown to the person as block q7m2xa", Duration: ms,
			Blocks: []agentkit.Block{{ID: "q7m2xa", Kind: "table", Title: "Sun", Body: `{"columns":["a"],"rows":[]}`, Replaces: "k3f9qa"}}},
		agentkit.Token{Frame: 0, Text: "It is "},
		agentkit.Token{Frame: 0, Text: "sunny."},
		agentkit.TurnEnd{Frame: 0, Tokens: agentkit.TokenCount{Total: 42}},
		aboutMessage{text: "and tomorrow?", context: "<work-item>forecast</work-item>", label: "About · Forecast"},
		agentkit.TurnStart{Frame: 0},
		agentkit.Token{Frame: 0, Text: "Rain."},
		agentkit.TurnEnd{Frame: 0},
		aboutMessage{context: "Run now."},
	}
}

func TestConvergence_FixtureIsCurrent(t *testing.T) {
	var steps []convergenceStep
	var v transcript.View
	now := time.Unix(0, 0)
	for _, item := range convergenceStream() {
		var step convergenceStep
		switch e := item.(type) {
		case string:
			v = transcript.PushUser(v, e, "")
			step.User = e
		case aboutMessage:
			v = transcript.PushUser(v, e.text, transcript.AboutOf(e.context, e.label))
			step.User, step.Context = e.text, view.ContextOf(e.context, e.label)
		case agentkit.Event:
			v = transcript.Apply(v, e, now)
			frame, ok := chatEvent("c1", e)
			if !ok {
				t.Fatalf("%T has no wire form", e)
			}
			raw, err := json.Marshal(frame)
			if err != nil {
				t.Fatal(err)
			}
			step.Event = raw
		}
		step.View = neutral(v)
		steps = append(steps, step)
	}
	body, err := json.MarshalIndent(map[string]any{"steps": steps}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want := "// Generated by internal/serve's TestConvergence_FixtureIsCurrent: a chat event stream as the daemon\n" +
		"// sends it, and the view the terminal's fold shows after every step. convergence.spec.ts folds the\n" +
		"// same frames with chat-model.ts. Do not edit: go test ./internal/serve -run TestConvergence -update-convergence\n" +
		"export const CONVERGENCE = " + string(body) + ";\n"
	if *updateConvergence {
		if err := os.WriteFile(convergenceFixture, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(convergenceFixture)
	if err != nil {
		t.Fatalf("reading the fixture: %v", err)
	}
	if string(got) != want {
		t.Fatalf("%s is out of date; run: go test ./internal/serve -run TestConvergence -update-convergence", strings.TrimPrefix(convergenceFixture, "../../"))
	}
}
