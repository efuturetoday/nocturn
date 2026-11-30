package voice

import (
	"context"
	"log/slog"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
)

// DefaultBudget bounds one session's wall clock. A live model bills per audio minute, so a session
// nobody hung up is a running cost — unlike a stalled turn, which simply sits there. Fail closed on
// time, not on the user remembering to disconnect.
const DefaultBudget = 15 * time.Minute

// DefaultIdle is how long a conversation waits after a reply before hanging up on its own.
//
// Two scenarios pull in opposite directions and this is where they meet. "What time is it" wants the
// session shut immediately afterwards, or the device sits there listening to the room and the model
// answers half-sentences it was never asked. "What's on today" — "and tomorrow?" wants it open, or
// every follow-up needs the wake word again.
//
// So: open long enough for a follow-up, closed before it becomes an open microphone. Alexa and
// Google settled on a few seconds for the same reason.
//
// It is measured from LiveTurnDone, which is the model finishing GENERATION — the device may still
// have a couple of seconds of it queued. The window therefore covers both, and the silence a person
// actually experiences is shorter than the number. Waiting for the device to report itself drained
// would be exact and needs a round trip to learn something this can simply absorb.
const DefaultIdle = 10 * time.Second

// Observer watches a session without steering it — for logging, for showing the phone what the
// speaker in the other room is doing. A nil Observer is fine; every method is optional.
//
// Making tool activity visible is not decoration: an always-on microphone that acts on the
// household's behalf should be auditable from a screen the user actually holds.
//
// An implementation must be safe for concurrent use: Said comes from the event loop while ToolRan
// comes from each tool's own goroutine, and several tools can be in flight at once.
type Observer interface {
	Said(role agentkit.Role, text string)
	ToolRan(name, args, result string, err error)
}

// watchers joins the driver's observer with the device's own, when the device is one: a phone shows
// its user the transcript and the tools that ran, and it is the Sink it handed in that knows where
// to send them. Either may be nil; the result is nil when neither is.
func watchers(driver Observer, dev Device) Observer {
	own, _ := dev.(Observer)
	switch {
	case driver == nil:
		return own
	case own == nil:
		return driver
	}
	return observers{driver, own}
}

type observers []Observer

func (o observers) Said(role agentkit.Role, text string) {
	for _, w := range o {
		w.Said(role, text)
	}
}

func (o observers) ToolRan(name, args, result string, err error) {
	for _, w := range o {
		w.ToolRan(name, args, result, err)
	}
}

// Option configures a Driver.
type Option func(*Driver)

// WithResultFilter passes every tool result through f before the model hears it, as
// runtime.WithResultFilter does for a typed session.
func WithResultFilter(f agentkit.ResultFilter) Option { return func(d *Driver) { d.filter = f } }

// WithToolContext adds fn to what the ctx every tool call of a session runs under passes through,
// before the gate machinery is installed on it: what the caller's policy reads from it, such as whom
// the work is for. Several apply in the order given.
func WithToolContext(fn func(context.Context) context.Context) Option {
	return func(d *Driver) { d.toolCtx = append(d.toolCtx, fn) }
}

// WithIdle overrides DefaultIdle. A non-positive value disables hanging up on silence, which leaves
// only the budget — deliberately possible, and deliberately not the default.
func WithIdle(t time.Duration) Option { return func(d *Driver) { d.idle = t } }

// WithSystemFunc sets what builds the system instruction, called once per session with the speaker
// and the tools that session was given.
//
// A function rather than a string because the prompt is not a constant: it carries the memory index,
// which changes as the assistant writes notes, it names the speaker when one is recognised, and what
// it says about the tools must match the session's own cage. A string fixed when the workspace was
// assembled would hand every session the state of the day the daemon started.
//
// Once per session and not more often is not a choice: a live session's system instruction travels
// in the setup frame and cannot be replaced afterwards. Anything the model needs to learn mid-
// conversation has to be something it asks for — see the whoami tool.
func WithSystemFunc(f func(speaker string, tools agentkit.ToolSet) string) Option {
	return func(d *Driver) { d.system = f }
}

// WithBudget overrides DefaultBudget. A non-positive value is ignored — there is no "unlimited",
// because unlimited is the failure mode this budget exists to prevent.
func WithBudget(t time.Duration) Option {
	return func(d *Driver) {
		if t > 0 {
			d.budget = t
		}
	}
}

// WithObserver attaches a session watcher. A nil observer is ignored.
func WithObserver(o Observer) Option {
	return func(d *Driver) {
		if o != nil {
			d.observer = o
		}
	}
}

// WithLogger sets the driver's logger. A nil logger is ignored.
func WithLogger(l *slog.Logger) Option {
	return func(d *Driver) {
		if l != nil {
			d.log = l
		}
	}
}
