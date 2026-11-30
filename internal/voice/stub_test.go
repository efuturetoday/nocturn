package voice

import (
	"context"
	"sync"

	"github.com/efuturetoday/nocturn/agentkit"
)

// The stubs below are for the package's own tests of its unexported pieces. They record rather than
// script: a piece tested on its own is called directly, so nothing needs to be pushed at it.

// stubSession records what was sent to the model, and fails a send when told to.
type stubSession struct {
	fail error

	mu   sync.Mutex
	sent []agentkit.ToolResult
}

var _ agentkit.LiveSession = (*stubSession)(nil)

func (s *stubSession) SendAudio(context.Context, []byte) error { return s.fail }
func (s *stubSession) Events() <-chan agentkit.LiveEvent       { return nil }
func (s *stubSession) Close() error                            { return nil }

func (s *stubSession) SendResult(_ context.Context, r agentkit.ToolResult) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent = append(s.sent, r)
	return s.fail
}

func (s *stubSession) results() []agentkit.ToolResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]agentkit.ToolResult(nil), s.sent...)
}

// stubDevice records what the device was told to play and show, and fails when told to.
type stubDevice struct {
	fail error

	mu         sync.Mutex
	played     int
	interrupts int
	waiting    []bool
}

var _ Device = (*stubDevice)(nil)

func (d *stubDevice) Recv(ctx context.Context) ([]byte, error) { <-ctx.Done(); return nil, ctx.Err() }
func (d *stubDevice) Play([]byte) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.played++
	return d.fail
}

func (d *stubDevice) Interrupt() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.interrupts++
	return d.fail
}
func (d *stubDevice) Heard() <-chan struct{}  { return nil }
func (d *stubDevice) Barged() <-chan struct{} { return nil }

func (d *stubDevice) Waiting(on bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.waiting = append(d.waiting, on)
	return d.fail
}

func (d *stubDevice) shown() []bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]bool(nil), d.waiting...)
}
