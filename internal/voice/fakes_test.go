package voice_test

// The fakes the driver's and the manager's tests share: a scripted live session, a satellite, an
// observer, and an approver that waits for the test.

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/voice"
)

// fakeLive hands out one scripted session. The test pushes events onto it and reads back what the
// driver sent, so a whole conversation runs with no provider and no network.
type fakeLive struct {
	sess *fakeSession
	conv []agentkit.Message
	spec []agentkit.ToolSpec
}

func (f *fakeLive) Open(_ context.Context, conv []agentkit.Message, tools []agentkit.ToolSpec) (agentkit.LiveSession, error) {
	f.conv, f.spec = conv, tools
	return f.sess, nil
}

type fakeSession struct {
	events  chan agentkit.LiveEvent
	audio   chan []byte
	results chan agentkit.ToolResult
	notes   chan string
	once    sync.Once
}

func newSession() *fakeSession {
	return &fakeSession{
		events:  make(chan agentkit.LiveEvent, 16),
		audio:   make(chan []byte, 16),
		results: make(chan agentkit.ToolResult, 16),
		notes:   make(chan string, 16),
	}
}

func (s *fakeSession) SendAudio(_ context.Context, pcm []byte) error { s.audio <- pcm; return nil }

// An interim result is an announcement, not the answer: it goes to notes so a test can assert on
// each independently.
func (s *fakeSession) SendResult(_ context.Context, r agentkit.ToolResult) error {
	if r.Pending {
		s.notes <- r.Result
		return nil
	}
	s.results <- r
	return nil
}
func (s *fakeSession) Events() <-chan agentkit.LiveEvent { return s.events }
func (s *fakeSession) Close() error                      { s.once.Do(func() { close(s.events) }); return nil }
func (s *fakeSession) push(ev agentkit.LiveEvent)        { s.events <- ev }

// fakeDevice is a satellite that never speaks unless the test tells it to.
type fakeDevice struct {
	heard  chan struct{}
	barged chan struct{}

	mic        chan []byte
	played     chan []byte
	interrupts chan struct{}
	waiting    chan bool
}

func newDevice() *fakeDevice {
	return &fakeDevice{
		waiting:    make(chan bool, 4),
		mic:        make(chan []byte),
		played:     make(chan []byte, 16),
		interrupts: make(chan struct{}, 4),
	}
}

func (d *fakeDevice) Recv(ctx context.Context) ([]byte, error) {
	select {
	case pcm, ok := <-d.mic:
		if !ok {
			return nil, io.EOF
		}
		return pcm, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (d *fakeDevice) Play(pcm []byte) error { d.played <- pcm; return nil }

// Heard: silent by default, so a test that does not care about the idle window never trips it. A
// test that does sends on heard itself.
func (d *fakeDevice) Heard() <-chan struct{}  { return d.heard }
func (d *fakeDevice) Barged() <-chan struct{} { return d.barged }
func (d *fakeDevice) Interrupt() error        { d.interrupts <- struct{}{}; return nil }

// Waiting records that the conversation was blocked on a human, so a test can assert the device was
// told — and told again when the wait ended.
func (d *fakeDevice) Waiting(on bool) error {
	select {
	case d.waiting <- on:
	default: // a test that does not care about this must not deadlock the approval it triggered
	}
	return nil
}

// fakeObserver reports what the session committed, which is also how a test observes that the
// event loop has processed a turn — no sleeps.
type fakeObserver struct{ said chan agentkit.Message }

func newObserver() *fakeObserver { return &fakeObserver{said: make(chan agentkit.Message, 16)} }

func (o *fakeObserver) Said(role agentkit.Role, text string) {
	o.said <- agentkit.Message{Role: role, Content: text}
}
func (o *fakeObserver) ToolRan(string, string, string, error) {}

// tool builds a named tool whose Call runs fn.
func tool(name string, fn func(ctx context.Context, args string) (string, error)) agentkit.Tool {
	t, err := agentkit.NewTool(name, "test tool", fn)
	if err != nil {
		panic(err)
	}
	return t
}

func toolset(t *testing.T, tools ...agentkit.Tool) agentkit.ToolSet {
	t.Helper()
	ts, err := agentkit.NewToolSet(tools...)
	if err != nil {
		t.Fatalf("NewToolSet: %v", err)
	}
	return ts
}

// cage is a driver's cage that gives every session the same tools.
func cage(ts agentkit.ToolSet) func() agentkit.ToolSet { return func() agentkit.ToolSet { return ts } }

func allow() gate.Policy {
	return gate.PolicyFunc(func(context.Context, gate.Action) gate.Ruling { return gate.Allowed() })
}

// run starts a driver in the background and returns a func that waits for its transcript.
func run(t *testing.T, d *voice.Driver, dev voice.Device, conv []agentkit.Message) func() []agentkit.Message {
	t.Helper()
	var (
		msgs []agentkit.Message
		err  error
		done = make(chan struct{})
	)
	go func() {
		defer close(done)
		msgs, err = d.Run(t.Context(), dev, conv, nil)
	}()
	return func() []agentkit.Message {
		t.Helper()
		<-done
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Fatalf("Run: %v", err)
		}
		return msgs
	}
}

// blockingApprover stands in for a human still making up their mind: it does not answer until the
// test says so.
type blockingApprover struct{ release chan struct{} }

var _ gate.Approver = blockingApprover{}

func (b blockingApprover) Ask(ctx context.Context, a gate.Action, _ gate.Recall, _ []gate.Grant) (bool, gate.Grant, gate.Recall, error) {
	select {
	case <-b.release:
		return true, gate.Grant{Kind: a.Kind, Target: a.Target}, gate.RecallNever, nil
	case <-ctx.Done():
		return false, gate.Grant{}, gate.RecallNever, ctx.Err()
	}
}
