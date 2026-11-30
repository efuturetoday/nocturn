package chat_test

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/runtime"
	"github.com/efuturetoday/nocturn/internal/chat"
)

// errEndpoint is what the model endpoint answers while it is broken.
var errEndpoint = errors.New("HTTP 404: model not found")

// flakyLLM calls a tool at the start of every turn and fails on the tool's result while broken, so a
// failed turn leaves a partial answer (the call and its result) in the transcript. Once fixed it
// answers. Every conversation it is sent is kept, with the model the turn asked for.
type flakyLLM struct {
	mu     sync.Mutex
	broken bool
	hold   chan struct{} // while set, a turn waits for it to close (or for its cancellation)
	convs  [][]agentkit.Message
	models []string
}

func (l *flakyLLM) Next(ctx context.Context, conv []agentkit.Message, _ []agentkit.ToolSpec) (agentkit.Step, error) {
	l.mu.Lock()
	hold := l.hold
	l.mu.Unlock()
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
			return agentkit.Step{}, ctx.Err()
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.convs = append(l.convs, conv)
	l.models = append(l.models, agentkit.ModelFrom(ctx))
	if conv[len(conv)-1].Role != agentkit.RoleTool {
		return agentkit.Step{ToolCalls: []agentkit.ToolCall{{ID: "c1", Tool: "probe", Args: "{}"}}}, nil
	}
	if l.broken {
		return agentkit.Step{}, errEndpoint
	}
	return agentkit.Step{Answer: "done"}, nil
}

func (l *flakyLLM) fix() {
	l.mu.Lock()
	l.broken = false
	l.mu.Unlock()
}

// last is the newest conversation the model was sent and the model it was asked for.
func (l *flakyLLM) last() ([]agentkit.Message, string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.convs[len(l.convs)-1], l.models[len(l.models)-1]
}

// turnEnds counts the frame-0 turn ends a manager streams, and keeps the order of turn starts and
// retries it is told of.
type turnEnds struct {
	mu    sync.Mutex
	ended int
	order []string
}

func (e *turnEnds) watch(m *chat.Manager) {
	m.OnEvent(func(_ string, ev agentkit.Event) {
		e.mu.Lock()
		defer e.mu.Unlock()
		switch ev := ev.(type) {
		case agentkit.TurnStart:
			if ev.Frame == 0 {
				e.order = append(e.order, "start")
			}
		case agentkit.TurnEnd:
			if ev.Frame == 0 {
				e.ended++
			}
		}
	})
	m.OnRetry(func(string) {
		e.mu.Lock()
		e.order = append(e.order, "retried")
		e.mu.Unlock()
	})
}

func (e *turnEnds) count() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.ended
}

func roles(msgs []agentkit.Message) []agentkit.Role {
	out := make([]agentkit.Role, len(msgs))
	for i, m := range msgs {
		out[i] = m.Role
	}
	return out
}

func countUser(msgs []agentkit.Message) int {
	n := 0
	for _, m := range msgs {
		if m.Role == agentkit.RoleUser {
			n++
		}
	}
	return n
}

// retryFixture is a manager whose first turn on id went well and whose second failed with a partial
// answer.
func retryFixture(t *testing.T) (*chat.Manager, *chat.Store, *flakyLLM, *turnEnds, string) {
	t.Helper()
	llm := &flakyLLM{}
	m, store := newManagerRT(t, toolRuntime(t, llm, okTool(t, "probe")))
	t.Cleanup(m.CloseAll)
	ends := &turnEnds{}
	ends.watch(m)
	id := "feed01"
	m.Submit(id, agentkit.Input{Text: "first"})
	if !eventually(func() bool { return ends.count() == 1 }) {
		t.Fatal("the first turn never ended")
	}
	llm.mu.Lock()
	llm.broken = true
	llm.mu.Unlock()
	m.Submit(id, agentkit.Input{Text: "second", Audio: &agentkit.Audio{MIME: "audio/ogg", Ref: "ab12", DurationMs: 900}})
	if !eventually(func() bool { return ends.count() == 2 && metaByID(t, store, id).Err != "" }) {
		t.Fatal("the second turn never failed")
	}
	return m, store, llm, ends, id
}

// A retry runs the failed turn again on the transcript before it: the owner's message is kept once,
// in the store and in what the model is sent, the failed turn's partial answer and its forest group
// are gone, Err is cleared, and the turn runs on the model the chat was set to after it failed.
func TestManager_Retry_RunsTheFailedTurnAgainOnce(t *testing.T) {
	m, store, llm, ends, id := retryFixture(t)
	if got, _ := m.Transcript(id); len(got) != 7 {
		t.Fatalf("failed turn left %v, want its call and result persisted after the message", roles(got))
	}

	turn, err := m.LastTurn(id)
	msg := turn.Message
	if err != nil || msg.Content != "second" || msg.Audio == nil {
		t.Fatalf("Failed = %+v, %v, want the owner's last message", msg, err)
	}
	if err := m.Configure(id, chat.Settings{Model: "fixed"}); err != nil {
		t.Fatal(err)
	}
	llm.fix()
	if err := m.Retry(id, turn, agentkit.Input{Text: msg.Content, Audio: msg.Audio}); err != nil {
		t.Fatalf("Retry: %v", err)
	}
	if !eventually(func() bool { return ends.count() == 3 && metaByID(t, store, id).Turns == 2 }) {
		t.Fatal("the retried turn never ended")
	}

	conv, model := llm.last()
	if countUser(conv) != 2 || conv[len(conv)-1].Role != agentkit.RoleTool {
		t.Errorf("the model was sent %v, want both owner messages once and the retried turn's own call", roles(conv))
	}
	if model != "fixed" {
		t.Errorf("retried turn ran on %q, want the chat's model as set after the failure", model)
	}
	msgs, _ := m.Transcript(id)
	want := []agentkit.Role{"user", "assistant", "tool", "assistant", "user", "assistant", "tool", "assistant"}
	if got := roles(msgs); len(got) != len(want) || countUser(msgs) != 2 || msgs[4].Content != "second" || msgs[4].Audio == nil {
		t.Errorf("transcript = %v, want %v with the message and its recording kept once", got, want)
	}
	if msgs[len(msgs)-1].Content != "done" {
		t.Errorf("last message = %+v, want the retried turn's answer", msgs[len(msgs)-1])
	}
	if tools, _ := m.Tools(id); len(tools) != 2 {
		t.Errorf("forest groups = %d, want one per turn", len(tools))
	}
	if meta := metaByID(t, store, id); meta.Err != "" || meta.Turns != 2 {
		t.Errorf("meta = %+v, want no Err and two turns", meta)
	}
	ends.mu.Lock()
	order := ends.order
	ends.mu.Unlock()
	if len(order) != 4 || order[2] != "retried" || order[3] != "start" {
		t.Errorf("order = %v, want OnRetry told before the retried turn starts", order)
	}
}

// A chat that is not live (a restarted daemon, a reaped session) retries from its store alone.
func TestManager_Retry_FromTheStoreAlone(t *testing.T) {
	m, store, llm, _, id := retryFixture(t)
	m.CloseAll()
	llm.fix()
	rt := toolRuntime(t, llm, okTool(t, "probe"))
	again := chat.NewManager(func(string) *runtime.Runtime { return rt }, store, slog.New(slog.DiscardHandler))
	defer again.CloseAll()
	ends := &turnEnds{}
	ends.watch(again)

	turn, err := again.LastTurn(id)
	if err != nil {
		t.Fatal(err)
	}
	if err := again.Retry(id, turn, agentkit.Input{Text: turn.Message.Content, Audio: turn.Message.Audio}); err != nil {
		t.Fatal(err)
	}
	if !eventually(func() bool { return ends.count() == 1 && metaByID(t, store, id).Turns == 2 }) {
		t.Fatal("the retried turn never ended")
	}
	if conv, _ := llm.last(); countUser(conv) != 2 {
		t.Errorf("the model was sent %v, want each owner message once", roles(conv))
	}
}

// A turn that went well is run again the same way: the answer is dropped and regenerated on the
// owner's message, which stays once.
func TestManager_Retry_RegeneratesAGoodTurn(t *testing.T) {
	m, store, llm, ends, id := retryFixture(t)
	llm.fix()
	m.Submit(id, agentkit.Input{Text: "third"})
	if !eventually(func() bool {
		return ends.count() == 3 && metaByID(t, store, id).Turns == 3 && metaByID(t, store, id).Err == ""
	}) {
		t.Fatal("the third turn never ended")
	}
	before, _ := m.Transcript(id)

	turn, err := m.LastTurn(id)
	if err != nil || turn.Message.Content != "third" {
		t.Fatalf("LastTurn = %+v, %v, want the owner's last message", turn.Message, err)
	}
	if err := m.Retry(id, turn, agentkit.Input{Text: turn.Message.Content}); err != nil {
		t.Fatal(err)
	}
	if !eventually(func() bool {
		return ends.count() == 4 && metaByID(t, store, id).Turns == 3 && metaByID(t, store, id).Err == ""
	}) {
		t.Fatal("the regenerated turn never ended")
	}
	after, _ := m.Transcript(id)
	if len(after) != len(before) || countUser(after) != countUser(before) {
		t.Errorf("transcript = %v, want %v again with the message once", roles(after), roles(before))
	}
}

// Retry and LastTurn are refused while a turn runs and when the chat has none.
func TestManager_Retry_Refusals(t *testing.T) {
	t.Run("an unknown chat", func(t *testing.T) {
		m := newManager(t)
		if err := m.Retry("feed03", chat.Turn{}, agentkit.Input{Text: "hi"}); !errors.Is(err, chat.ErrNoTurn) {
			t.Errorf("Retry = %v, want ErrNoTurn", err)
		}
	})

	t.Run("while a turn runs", func(t *testing.T) {
		m, _, llm, _, id := retryFixture(t)
		release := make(chan struct{})
		defer close(release)
		llm.mu.Lock()
		llm.hold = release
		llm.mu.Unlock()
		m.Submit(id, agentkit.Input{Text: "third"}) // a new message while the failure stands
		if _, err := m.LastTurn(id); !errors.Is(err, chat.ErrBusy) {
			t.Errorf("Failed = %v, want ErrBusy", err)
		}
		if err := m.Retry(id, chat.Turn{}, agentkit.Input{Text: "second"}); !errors.Is(err, chat.ErrBusy) {
			t.Errorf("Retry = %v, want ErrBusy", err)
		}
	})

	t.Run("a closed manager", func(t *testing.T) {
		m, _, _, _, id := retryFixture(t)
		m.CloseAll()
		if err := m.Retry(id, chat.Turn{}, agentkit.Input{Text: "second"}); !errors.Is(err, chat.ErrClosed) {
			t.Errorf("Retry = %v, want ErrClosed", err)
		}
	})
}

// A turn that ended between LastTurn and Retry is never the one dropped: the retry is refused as
// stale, and the turn that just finished stays.
func TestManager_Retry_RefusesATurnReadBeforeAnotherEnded(t *testing.T) {
	m, store, llm, ends, id := retryFixture(t)
	turn, err := m.LastTurn(id)
	if err != nil || turn.Message.Content != "second" {
		t.Fatalf("LastTurn = %+v, %v", turn.Message, err)
	}
	llm.fix()
	m.Submit(id, agentkit.Input{Text: "third"})
	if !eventually(func() bool { return ends.count() == 3 && metaByID(t, store, id).Turns == 3 }) {
		t.Fatal("the third turn never ended")
	}
	before, _ := m.Transcript(id)

	if err := m.Retry(id, turn, agentkit.Input{Text: turn.Message.Content}); !errors.Is(err, chat.ErrStale) {
		t.Fatalf("Retry = %v, want ErrStale", err)
	}
	after, _ := m.Transcript(id)
	if len(after) != len(before) || after[len(after)-1].Content != "done" || countUser(after) != 3 {
		t.Errorf("transcript = %v, want the third turn kept", roles(after))
	}
}
