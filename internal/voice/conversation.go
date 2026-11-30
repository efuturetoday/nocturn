package voice

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/efuturetoday/nocturn/agentkit"
)

// conversation is what one session's events act on: the device that plays the model's speech, the
// transcript that keeps what was said, and the dispatcher that runs what the model calls. It is
// driven by Run's event loop alone, which is what lets a Device's Play and Interrupt go without a
// lock of their own.
type conversation struct {
	dev      Device
	sess     agentkit.LiveSession
	tr       *transcript
	calls    *dispatcher
	observer Observer // nil: nobody is watching
	log      *slog.Logger

	// replying is whether the model is in the middle of a reply: it has spoken since its last turn
	// ended or was interrupted.
	replying bool
	// cut is a reply the device stopped over somebody talking, which the model has not yet ended. Its
	// remaining speech and words are discarded as they arrive: nobody heard the beginning, and the
	// person has moved on.
	cut bool
}

// bargeIn is the device's report that it stopped its speaker over somebody talking: the same as the
// model reporting an interruption, done before the model has noticed. What is still on its way to
// the device is dropped, the half-spoken reply is forgotten, and whatever more of it the model sends
// before it ends that reply is discarded. A reply already complete when the person spoke has nothing
// more to come, so nothing after it is cut.
func (c *conversation) bargeIn() error {
	if err := c.dev.Interrupt(); err != nil {
		return fmt.Errorf("voice: interrupt: %w", err)
	}
	c.tr.discardPartial()
	c.cut = c.replying
	return nil
}

// handle applies one live event. ctx is the session's tool context, which a dispatched call runs
// under. It returns an error only for conditions that end the session.
func (c *conversation) handle(ctx context.Context, ev agentkit.LiveEvent) error {
	c.trace(ev)
	switch e := ev.(type) {
	case agentkit.LiveCallsCancelled:
		// The provider has withdrawn these calls, so their work is now unwanted — including any
		// approval still sitting on somebody's phone, which must not grant authority for a call that
		// no longer exists. Cancelling the ctx unwinds the tool and the gate check together.
		if hit := c.calls.withdraw(e.IDs); len(hit) > 0 {
			c.log.Info("voice calls cancelled by the provider", "ids", hit)
		}
	case agentkit.LiveAudio:
		if c.cut {
			return nil // the rest of a reply the person talked over
		}
		c.replying = true
		if err := c.dev.Play(e.PCM); err != nil {
			return fmt.Errorf("voice: play: %w", err)
		}
	case agentkit.LiveInterrupted:
		// Drop the device's buffer first, then the half-spoken sentence: the user has moved on, and
		// keeping either would have the speaker answer a question that no longer stands.
		if err := c.dev.Interrupt(); err != nil {
			return fmt.Errorf("voice: interrupt: %w", err)
		}
		c.tr.discardPartial()
		c.replying, c.cut = false, false
	case agentkit.LiveUserText:
		c.tr.append(agentkit.RoleUser, e.Text)
	case agentkit.LiveModelText:
		if !c.cut {
			c.tr.append(agentkit.RoleAssistant, e.Text)
		}
	case agentkit.LiveTurnDone:
		c.replying, c.cut = false, false
		c.calls.turnDone()
		for _, m := range c.tr.commit() {
			if c.observer != nil {
				c.observer.Said(m.Role, m.Content)
			}
		}
	case agentkit.LiveToolCall:
		if e.Tool == hangUp {
			// Answered before ending, so the provider is not left with a call it never got a result
			// for — and answered synchronously, because there is nothing to do and the session is
			// about to go away underneath any goroutine that tried.
			_ = c.sess.SendResult(ctx, agentkit.ToolResult{ID: e.ID, Tool: e.Tool, Result: "ended"})
			c.log.Info("voice session ended by the model")
			return errHungUp
		}
		c.calls.dispatch(ctx, e)
	case agentkit.LiveError:
		return fmt.Errorf("voice: session: %w", e.Err)
	}
	return nil
}

// trace logs one live event at debug level. A duplex session is otherwise opaque from the outside:
// whether the provider ever sent an interruption, how a turn was punctuated, and whether calls get
// withdrawn are all questions that can only be answered by watching the stream, and guessing at them
// costs more than the log line does.
func (c *conversation) trace(ev agentkit.LiveEvent) {
	if !c.log.Enabled(context.Background(), slog.LevelDebug) {
		return
	}
	switch e := ev.(type) {
	case agentkit.LiveAudio:
		c.log.Debug("live audio", "bytes", len(e.PCM))
	case agentkit.LiveUserText:
		c.log.Debug("live user text", "text", e.Text)
	case agentkit.LiveModelText:
		c.log.Debug("live model text", "text", e.Text)
	case agentkit.LiveToolCall:
		c.log.Debug("live tool call", "id", e.ID, "tool", e.Tool, "args", e.Args)
	case agentkit.LiveCallsCancelled:
		c.log.Debug("live calls cancelled", "ids", e.IDs)
	case agentkit.LiveInterrupted:
		c.log.Debug("live interrupted")
	case agentkit.LiveTurnDone:
		c.log.Debug("live turn done")
	case agentkit.LiveError:
		c.log.Debug("live error", "err", e.Err)
	}
}
