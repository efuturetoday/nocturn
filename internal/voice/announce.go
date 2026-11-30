package voice

import (
	"context"
	"log/slog"
	"sync"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
)

// callKey carries the id of the tool call a gate check belongs to. The gate hands an approver only
// the Action — a kind and a target — but answering the model requires the call's id, and the only
// layer that knows both is the one that dispatched the call.
type callKey struct{}

func withCall(ctx context.Context, call agentkit.LiveToolCall) context.Context {
	return context.WithValue(ctx, callKey{}, call)
}

// announcing wraps inner so that every ask first tells the model and the device what is pending.
// It returns nil unchanged when there is no approver — the unattended posture has nothing to
// announce, because nobody is being waited for.
func announcing(inner gate.Approver, sess agentkit.LiveSession, dev Device, log *slog.Logger) gate.Approver {
	if inner == nil {
		return nil
	}
	return &announcingApprover{inner: inner, sess: sess, dev: dev, log: log}
}

// announcingApprover states the reason for a wait before blocking on it.
//
// Only this layer knows the reason. From the model's side a pending call is opaque — it sees that
// it called something and that nothing came back, and cannot tell a slow server from a human
// holding a phone. Left to guess, an assistant asked to explain the wait would sometimes send
// people to a device where nothing is pending, which is worse than silence.
//
// It answers the CALL rather than speaking into the conversation. Injected text counts as somebody
// talking, so it interrupts the model mid-sentence and makes it abandon what it was saying — the
// exact rudeness the announcement exists to prevent. An interim result is data about a call the
// model already made, and arrives without anyone appearing to speak.
//
// One approver serves one session, whose calls run concurrently, so two asks can be out at once. The
// device is told when the FIRST begins and when the LAST ends: a session is waiting on a person as
// long as any ask is, and an answer to one of two must not tell the room that nothing is pending.
type announcingApprover struct {
	inner gate.Approver
	sess  agentkit.LiveSession
	dev   Device
	log   *slog.Logger

	mu      sync.Mutex
	pending int // asks out now
}

var _ gate.Approver = (*announcingApprover)(nil)

func (a *announcingApprover) Ask(ctx context.Context, act gate.Action, ceiling gate.Recall, suggest []gate.Grant) (bool, gate.Grant, gate.Recall, error) {
	call, ok := ctx.Value(callKey{}).(agentkit.LiveToolCall)
	if !ok {
		// A gate check outside a live tool call — nothing to answer, so nothing to announce.
		return a.inner.Ask(ctx, act, ceiling, suggest)
	}
	target := act.Kind
	if act.Target != "" {
		target += " " + act.Target
	}
	interim := agentkit.ToolResult{
		ID: call.ID, Tool: call.Tool, Pending: true,
		Result: "Waiting for the person to approve this on their paired device: " + target +
			". Tell them once, briefly, then carry on.",
	}
	// A failed announcement must not stop the approval: the wait is the important part, the
	// narration is not. It is logged and the ask proceeds.
	if err := a.sess.SendResult(ctx, interim); err != nil {
		a.log.Warn("voice: could not announce a pending approval", "err", err)
	}

	// And show it. The narration above reaches whoever is listening; this reaches whoever walks past
	// the device and wonders why it went quiet. Failing to show it must not stop the approval either.
	a.wait(+1)
	defer a.wait(-1)

	return a.inner.Ask(ctx, act, ceiling, suggest)
}

// wait counts an ask in (+1) or out (-1), and tells the device when the session starts waiting on a
// person and when it stops. Under the lock, so two asks ending at once cannot report out of order.
func (a *announcingApprover) wait(delta int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	before := a.pending
	a.pending += delta
	switch {
	case before == 0 && a.pending == 1:
		if err := a.dev.Waiting(true); err != nil {
			a.log.Warn("voice: could not show a pending approval", "err", err)
		}
	case before == 1 && a.pending == 0:
		if err := a.dev.Waiting(false); err != nil {
			a.log.Warn("voice: could not clear a pending approval", "err", err)
		}
	}
}
