package voice

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/speaker"
)

// Driver holds everything a session needs and is safe to reuse across sessions: Run builds all
// per-session state locally.
type Driver struct {
	live     agentkit.LiveLLM
	tools    func() agentkit.ToolSet
	policy   gate.Policy
	grants   gate.Grants
	approver gate.Approver

	system   func(speaker string, tools agentkit.ToolSet) string
	budget   time.Duration
	idle     time.Duration
	observer Observer
	filter   agentkit.ResultFilter // rewrites every tool result before the model hears it; nil = none
	toolCtx  []func(context.Context) context.Context
	log      *slog.Logger
}

// New builds a Driver over live, exposing the tools the cage gives each session, gated by
// policy/grants/approver.
//
// The caller owns the cage: whichever tools are in the set are the tools a voice session can reach,
// and a tool that is absent cannot be denied because it cannot be named. tools is asked once per
// session, when it opens, so a change to what the cage holds takes effect with the next wake word —
// a live session declares its tools in its setup and cannot be handed others afterwards. A nil
// approver is the unattended posture — an Ask with no covering grant then fails closed, which is the
// right default for a device with no screen.
func New(live agentkit.LiveLLM, tools func() agentkit.ToolSet, policy gate.Policy, grants gate.Grants, approver gate.Approver, opts ...Option) *Driver {
	d := &Driver{
		live:     live,
		tools:    tools,
		policy:   policy,
		grants:   grants,
		approver: approver,
		budget:   DefaultBudget,
		idle:     DefaultIdle,
		log:      slog.Default(),
	}
	for _, o := range opts {
		o(d)
	}
	return d
}

// Run holds one conversation with dev, seeded with conv, until the device disconnects, the budget
// expires, or ctx is cancelled. It returns the transcript of what was said — the caller decides
// where that goes, so the driver needs no store.
func (d *Driver) Run(ctx context.Context, dev Device, conv []agentkit.Message, who func() speaker.Identity) ([]agentkit.Message, error) {
	if who == nil {
		who = func() speaker.Identity { return speaker.Identity{} } // no microphone knows anybody
	}
	// Covers the early return below; the normal path cancels explicitly in its teardown closure, and
	// a second cancel is a no-op.
	ctx, cancel := context.WithTimeout(ctx, d.budget)
	defer cancel()

	tools := d.tools()
	sess, err := d.live.Open(ctx, d.seed(conv, who, tools), append(tools.Specs(), hangUpSpec))
	if err != nil {
		return conv, fmt.Errorf("voice: open session: %w", err)
	}

	toolCtx := d.toolContext(ctx, sess, dev, who)
	obs := watchers(d.observer, dev)

	// The microphone pump is its own goroutine: it blocks on the device, and the event loop blocks
	// on the model. Neither may wait for the other, or the conversation deadlocks. It exits
	// when the device errors or ctx ends, and its channel is buffered, so it can always finish its
	// send even if Run has already returned.
	uplink := make(chan error, 1)
	go func() { uplink <- pump(ctx, dev, sess) }()

	c := &conversation{
		dev:      dev,
		sess:     sess,
		tr:       newTranscript(conv),
		calls:    &dispatcher{tools: tools, sess: sess, observer: obs, log: d.log},
		observer: obs,
		log:      d.log,
	}

	// Teardown order is load-bearing, so it is spelled out rather than left to defer stacking:
	// cancel FIRST, so a tool still blocked on a human approval is released immediately — waiting
	// on it first would hold the session open for as long as the approval takes, up to the whole
	// budget, long after the caller hung up.
	defer func() {
		cancel()
		c.calls.wait()
		sess.Close()
	}()

	return d.loop(ctx, toolCtx, c, uplink)
}

// seed is what the session opens with: the system instruction, built now for whoever is speaking and
// the tools this session has, ahead of the conversation so far.
func (d *Driver) seed(conv []agentkit.Message, who func() speaker.Identity, tools agentkit.ToolSet) []agentkit.Message {
	if d.system == nil {
		return conv
	}
	prompt := d.system(who().Name, tools)
	if prompt == "" {
		return conv
	}
	return append([]agentkit.Message{{Role: agentkit.RoleSystem, Content: prompt}}, conv...)
}

// toolContext is the ctx every tool Call of the session runs under.
//
// The gate machinery rides on it. This one install covers the whole session: each tool's own
// gate.Check finds it here, exactly as it does inside a turn. The approver is decorated so the
// conversation is told WHY it is about to wait. The speaker rides here so a tool can act on the
// right person's behalf without the model having to name them — and without being able to name the
// wrong one.
func (d *Driver) toolContext(ctx context.Context, sess agentkit.LiveSession, dev Device, who func() speaker.Identity) context.Context {
	for _, fn := range d.toolCtx {
		ctx = fn(ctx)
	}
	ctx = speaker.NewContext(
		gate.WithLogger(gate.With(ctx, d.policy, d.grants, announcing(d.approver, sess, dev, d.log)), agentkit.SlogLogger(d.log)),
		who)
	if d.filter != nil {
		ctx = agentkit.WithResultFilter(ctx, d.filter)
	}
	return ctx
}

// loop hands the session's events to c until something ends the conversation: the budget or the
// caller's ctx, the device going away, a silence, the provider closing the stream, the model hanging
// up, or an event c cannot apply. The device failing and an event that cannot be applied are errors;
// every other ending is a normal one.
func (d *Driver) loop(ctx, toolCtx context.Context, c *conversation, uplink <-chan error) ([]agentkit.Message, error) {
	idle := newSilence(d.idle)
	defer idle.stop()

	for {
		select {
		case <-ctx.Done():
			// A session that ran out its budget ended normally — it is a cost guard, not a failure —
			// but it must be visible, or a conversation that died on the clock looks like a device bug.
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				d.log.Info("voice session ended on its budget", "budget", d.budget)
			}
			return c.tr.messages(), nil
		case err := <-uplink:
			return c.tr.messages(), err
		case <-c.dev.Heard():
			// Somebody is still there. This is the device's own detector, so it arrives while a person
			// is drawing breath rather than after the model has understood a sentence.
			idle.stop()
		case <-c.dev.Barged():
			// Somebody talked over the reply, and the device has already stopped its speaker. That is
			// someone still there as well as a reply cut short.
			idle.stop()
			if err := c.bargeIn(); err != nil {
				return c.tr.messages(), err
			}
		case <-idle.expired():
			d.log.Info("voice session ended on silence", "idle", d.idle)
			return c.tr.messages(), nil
		case ev, ok := <-c.sess.Events():
			if !ok {
				return c.tr.messages(), nil
			}
			if err := c.handle(toolCtx, ev); err != nil {
				if errors.Is(err, errHungUp) {
					return c.tr.messages(), nil
				}
				return c.tr.messages(), err
			}
			idle.after(ev, c.calls.busy())
		}
	}
}
