package voice

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
)

// recorder is an Observer that keeps what it was told. ToolRan comes from each call's goroutine.
type recorder struct {
	mu   sync.Mutex
	said []string
	ran  []string
}

func (r *recorder) Said(role agentkit.Role, text string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.said = append(r.said, string(role)+":"+text)
}

func (r *recorder) ToolRan(name, args, result string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	line := name + "(" + args + ")=" + result
	if err != nil {
		line += " err"
	}
	r.ran = append(r.ran, line)
}

func TestDispatcher(t *testing.T) {
	failed := errors.New("disk on fire")
	tests := []struct {
		name string
		call string
		// The tool's answer. block holds it until the test has done what happens meanwhile.
		out      string
		err      error
		block    bool
		meantime func(*dispatcher)

		wantAnswer bool
		wantResult string
		wantErr    string
		wantLate   bool
		wantRan    string
	}{
		{
			name:       "a call is run and answered",
			call:       "time_now",
			out:        "12:00",
			wantAnswer: true,
			wantResult: "12:00",
			wantRan:    "time_now({})=12:00",
		},
		{
			name:       "an unknown tool is answered with an error",
			call:       "nope",
			wantAnswer: true,
			wantErr:    `unknown tool "nope"`,
			wantRan:    "nope({})= err",
		},
		{
			name:       "a failing tool is answered with its error",
			call:       "time_now",
			err:        failed,
			wantAnswer: true,
			wantErr:    failed.Error(),
			wantRan:    "time_now({})= err",
		},
		{
			name:       "an answer after a finished turn is late",
			call:       "time_now",
			out:        "12:00",
			block:      true,
			meantime:   (*dispatcher).turnDone,
			wantAnswer: true,
			wantResult: "12:00",
			wantLate:   true,
			wantRan:    "time_now({})=12:00",
		},
		{
			name:     "a withdrawn call is not answered",
			call:     "time_now",
			out:      "12:00",
			block:    true,
			meantime: func(dp *dispatcher) { dp.withdraw([]string{"c1"}) },
			// The tool may see its context cancelled or its release first; either way the provider
			// has forgotten the id, and gets no answer for it.
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			started, release := make(chan struct{}), make(chan struct{})
			tool, err := agentkit.NewTool("time_now", "test tool", func(ctx context.Context, _ string) (string, error) {
				if tt.block {
					close(started)
					select {
					case <-release:
					case <-ctx.Done():
						return "", ctx.Err()
					}
				}
				return tt.out, tt.err
			})
			if err != nil {
				t.Fatal(err)
			}
			tools, err := agentkit.NewToolSet(tool)
			if err != nil {
				t.Fatal(err)
			}
			sess, obs := &stubSession{}, &recorder{}
			dp := &dispatcher{tools: tools, sess: sess, observer: obs, log: slog.New(slog.DiscardHandler)}

			dp.dispatch(t.Context(), agentkit.LiveToolCall{ID: "c1", Tool: tt.call, Args: "{}"})
			if tt.block {
				<-started
				if !dp.busy() {
					t.Error("busy = false while the call runs")
				}
				tt.meantime(dp)
				close(release)
			}
			dp.wait()

			if dp.busy() {
				t.Error("busy = true after every call finished")
			}
			got := sess.results()
			if !tt.wantAnswer {
				if len(got) != 0 {
					t.Errorf("answered %+v, want no answer", got)
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("answered %d times, want once: %+v", len(got), got)
			}
			res := got[0]
			if res.ID != "c1" || res.Tool != tt.call || res.Result != tt.wantResult || res.Late != tt.wantLate {
				t.Errorf("result = %+v, want c1/%s/%q late=%v", res, tt.call, tt.wantResult, tt.wantLate)
			}
			switch {
			case tt.wantErr == "" && res.Err != nil:
				t.Errorf("err = %v, want none", res.Err)
			case tt.wantErr != "" && (res.Err == nil || !strings.Contains(res.Err.Error(), tt.wantErr)):
				t.Errorf("err = %v, want %q", res.Err, tt.wantErr)
			}
			if len(obs.ran) != 1 || obs.ran[0] != tt.wantRan {
				t.Errorf("observer saw %q, want %q", obs.ran, tt.wantRan)
			}
		})
	}
}

// The tool runs under the context it was dispatched with, so the gate machinery and the speaker
// installed on it reach the tool's own checks — and under the call, so an approver can answer it.
func TestDispatcher_ToolSeesTheSessionContextAndItsCall(t *testing.T) {
	type key struct{}
	var (
		value any
		call  agentkit.LiveToolCall
	)
	tool, err := agentkit.NewTool("probe", "test tool", func(ctx context.Context, _ string) (string, error) {
		value = ctx.Value(key{})
		call, _ = ctx.Value(callKey{}).(agentkit.LiveToolCall)
		return "", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	tools, err := agentkit.NewToolSet(tool)
	if err != nil {
		t.Fatal(err)
	}
	dp := &dispatcher{tools: tools, sess: &stubSession{}, log: slog.New(slog.DiscardHandler)}
	dp.dispatch(context.WithValue(t.Context(), key{}, "gate"), agentkit.LiveToolCall{ID: "c7", Tool: "probe"})
	dp.wait()
	if value != "gate" || call.ID != "c7" {
		t.Errorf("tool saw value %v and call %+v, want the session's context and call c7", value, call)
	}
}

// A call is in flight from the moment the event loop dispatches it, not from when its goroutine
// first runs: the loop goes on handling events in between. A withdrawal in that window must still
// stop the call before its tool — and the gate check inside it — ever runs, and a finished turn in
// it must see a call running, or the silence timer starts while the call is still to come.
func TestDispatcher_CallIsInFlightBeforeItsGoroutineRuns(t *testing.T) {
	ran := false
	tool, err := agentkit.NewTool("time_now", "test tool", func(context.Context, string) (string, error) {
		ran = true
		return "12:00", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	tools, err := agentkit.NewToolSet(tool)
	if err != nil {
		t.Fatal(err)
	}
	var held []func()
	sess, obs := &stubSession{}, &recorder{}
	dp := &dispatcher{
		tools: tools, sess: sess, observer: obs, log: slog.New(slog.DiscardHandler),
		launch: func(f func()) { held = append(held, f) },
	}

	dp.dispatch(t.Context(), agentkit.LiveToolCall{ID: "c1", Tool: "time_now", Args: "{}"})
	if !dp.busy() {
		t.Error("busy = false between dispatch and the call's goroutine")
	}
	if hit := dp.withdraw([]string{"c1"}); !slices.Equal(hit, []string{"c1"}) {
		t.Errorf("withdraw = %q, want [c1]", hit)
	}
	for _, f := range held {
		f()
	}

	if ran {
		t.Error("the tool ran for a call withdrawn before its goroutine started")
	}
	if got := sess.results(); len(got) != 0 {
		t.Errorf("answered %+v, want no answer", got)
	}
	if len(obs.ran) != 0 {
		t.Errorf("observer saw %q, want nothing", obs.ran)
	}
	if dp.busy() {
		t.Error("busy = true after the withdrawn call's goroutine returned")
	}
}
