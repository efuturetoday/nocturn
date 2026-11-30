package voice

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
)

// dispatcher runs the model's tool calls against the caged ToolSet and answers each one.
//
// Each call runs in a goroutine of its own, on purpose: a gated call can block for as long as a
// human takes to answer on another device. Running it on the event loop would stall the audio path
// — including the model's own "hold on, I need permission for that".
type dispatcher struct {
	tools    agentkit.ToolSet
	sess     agentkit.LiveSession
	observer Observer // nil: nobody is watching
	log      *slog.Logger

	pending  sync.WaitGroup // one per call goroutine; teardown waits so none outlives the session
	inflight inflight
	// turns completed so far: written by the event loop, read by each call when it answers. It is
	// how a call learns the conversation moved on without it.
	turns atomic.Uint64
	// launch starts a call's goroutine; nil is pending.Go. A test holds the goroutine with it, to
	// stand in the window between dispatch returning and the goroutine running.
	launch func(func())
}

// dispatch starts one call and returns at once. ctx is the session's tool context: it carries the
// gate machinery and the speaker every call runs under.
//
// The call is registered here, on the event loop, and released by its goroutine. Registering it
// inside the goroutine would leave a window in which the loop handles the next events without
// knowing the call exists: a withdrawal there would miss it, and its approval would still reach the
// phone; a finished turn there would start the silence timer while the call is still to run.
func (dp *dispatcher) dispatch(ctx context.Context, call agentkit.LiveToolCall) {
	issued := dp.turns.Load()
	ctx = dp.inflight.start(withCall(ctx, call), call.ID)
	dp.spawn(func() {
		defer dp.inflight.finish(call.ID)
		dp.invoke(ctx, call, issued)
	})
}

// spawn starts f as a call's goroutine.
func (dp *dispatcher) spawn(f func()) {
	if dp.launch != nil {
		dp.launch(f)
		return
	}
	dp.pending.Go(f)
}

// turnDone counts a completed turn, so a call still running learns that its answer is late.
func (dp *dispatcher) turnDone() { dp.turns.Add(1) }

// withdraw cancels the named calls and reports which were actually running.
func (dp *dispatcher) withdraw(ids []string) []string { return dp.inflight.cancel(ids) }

// busy reports whether any call is still running.
func (dp *dispatcher) busy() bool { return dp.inflight.running() > 0 }

// wait blocks until every call has finished. A session cancels its context first, so a call
// blocked on an approval is released rather than waited out.
func (dp *dispatcher) wait() { dp.pending.Wait() }

// invoke runs one tool call and answers it. Every outcome — unknown tool, gate denial, tool failure
// — is reported back to the model as a result, because a call left unanswered hangs the
// conversation, and a denial is something the model should say out loud rather than stall on.
//
// ctx is the call's own, registered by dispatch. A call withdrawn before its goroutine ran is not
// started at all: its tool would only carry a dead context into a gate check.
func (dp *dispatcher) invoke(ctx context.Context, call agentkit.LiveToolCall, issued uint64) {
	if ctx.Err() != nil {
		dp.log.Debug("voice tool call dropped before it ran", "tool", call.Tool, "id", call.ID, "err", ctx.Err())
		return
	}
	res := agentkit.ToolResult{ID: call.ID, Tool: call.Tool}
	if _, ok := dp.tools[call.Tool]; !ok {
		// Not reachable through a well-behaved model, but a hallucinated name must not be fatal.
		res.Err = fmt.Errorf("unknown tool %q", call.Tool)
	} else {
		// Through the set, as a typed turn calls: the gate's name check runs first, the tool knows its
		// own name on the ctx, and the result filter on ctx rewrites what it produced.
		res.Result, res.Err = dp.tools.Call(ctx, call.Tool, call.Args)
	}
	if dp.observer != nil {
		dp.observer.ToolRan(call.Tool, call.Args, res.Result, res.Err)
	}
	switch {
	case res.Err != nil && errors.Is(res.Err, gate.ErrDenied):
		dp.log.Info("voice tool denied", "tool", call.Tool, "err", res.Err)
	case res.Err != nil:
		dp.log.Warn("voice tool failed", "tool", call.Tool, "err", res.Err)
	}
	// A withdrawn call wants no answer, and a session that is shutting down cannot deliver one.
	// Reporting either way would address an id the provider has already forgotten.
	if ctx.Err() != nil {
		dp.log.Debug("voice tool result dropped", "tool", call.Tool, "id", call.ID, "err", ctx.Err())
		return
	}
	// A turn completed while this call was outstanding, so the person has moved on and the answer
	// must wait for a gap rather than cut into whatever they are talking about now.
	res.Late = dp.turns.Load() > issued
	if err := dp.sess.SendResult(ctx, res); err != nil {
		dp.log.Warn("voice tool result undeliverable", "tool", call.Tool, "err", err)
	}
}
