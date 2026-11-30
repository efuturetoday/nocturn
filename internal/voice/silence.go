package voice

import (
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
)

// silence is the idle window: a timer that runs only between a finished reply and the next sign of
// life, so a conversation is never hung up while anything is still happening. Stopped means nothing
// is counting.
type silence struct {
	window time.Duration // non-positive: never hang up on silence
	timer  *time.Timer
}

func newSilence(window time.Duration) *silence {
	// The duration is irrelevant: the timer is stopped before anything can read it, and only after
	// starts it.
	t := time.NewTimer(time.Hour)
	t.Stop()
	return &silence{window: window, timer: t}
}

// expired fires when the window has passed with nobody speaking.
func (s *silence) expired() <-chan time.Time { return s.timer.C }

// after starts or stops the window according to the event just handled. busy reports whether a
// tool call is still in flight.
//
// Only a finished reply starts it. Everything else stops it, and the two cases worth naming are the
// ones that stop it for a LONG time: a tool call, which may be doing something slow, and an approval,
// which is waiting on a person walking to another room. Hanging up on either would be hanging up
// precisely when the conversation is most valuable — and, in the approval case, when the human has
// already been asked to do something.
func (s *silence) after(ev agentkit.LiveEvent, busy bool) {
	if s.window <= 0 {
		return
	}
	switch ev.(type) {
	case agentkit.LiveTurnDone:
		// Not while a tool is still in flight: the model has finished SPEAKING, and the reply that
		// matters may still be waiting on what the tool returns.
		if busy {
			return
		}
		s.stop()
		s.timer.Reset(s.window)
	default:
		s.stop()
	}
}

// stop stops the timer and drains it, so a fire that raced the stop does not end the next silence
// early.
func (s *silence) stop() {
	if !s.timer.Stop() {
		select {
		case <-s.timer.C:
		default:
		}
	}
}
