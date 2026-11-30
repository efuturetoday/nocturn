package agentkit

import (
	"context"
	"sync"
)

// Session is a live conversation: a serialized turn loop driven by Submit (input in) and observed
// via Subscribe (event stream out). It owns the lifecycle around the turns: the input queue, the
// output stream, closing and cancelling. The turns themselves, and the history they grow, are the
// runner's.
type Session struct {
	runner *runner
	cancel context.CancelFunc // stops the internal turn loop (Close); ctx itself is NOT stored

	in   chan Input
	out  chan Event
	done chan struct{}

	mu         sync.Mutex
	turnCancel context.CancelFunc // cancels the in-flight turn (Cancel); nil when idle
}

// NewSession builds a Session and starts its internal turn loop under ctx. ctx is the session's
// LIFECYCLE: cancelling it (or Close) stops the loop, cancels any in-flight turn, and closes the
// Subscribe channel. Each Submit'd turn runs under a child of ctx decorated with the event sink, the
// per-turn timeout and fresh guards. Without WithLogger it uses NopLogger().
func NewSession(ctx context.Context, llm LLM, opts ...Option) *Session {
	r := newRunner(llm, opts)
	runCtx, cancel := context.WithCancel(ctx)
	s := &Session{
		runner: r,
		cancel: cancel,
		in:     make(chan Input, 16),
		out:    make(chan Event, 64),
		done:   make(chan struct{}),
	}
	go s.work(runCtx)
	return s
}

// Submit enqueues a user turn (serialized: turns run one at a time under the session ctx). It blocks
// only until the input is queued, or returns immediately if the session has stopped.
func (s *Session) Submit(input Input) {
	select {
	case s.in <- input:
	case <-s.done:
	}
}

// Subscribe returns the output stream: answer/reasoning tokens, tool events, turn lifecycle. It
// closes when the session ctx is cancelled or Close is called. Intended for a single consumer.
func (s *Session) Subscribe() <-chan Event { return s.out }

// Close stops the session: it cancels the internal loop and any in-flight turn and closes the
// Subscribe channel. Sugar for cancelling the ctx passed to NewSession; safe to call more than once.
func (s *Session) Close() {
	if s.cancel != nil {
		s.cancel()
	}
}

// Cancel aborts the in-flight turn (if any) without stopping the session: the turn ends with a
// context.Canceled error, its partial output is still appended and persisted, and the next Submit
// runs normally. A no-op when no turn is running.
func (s *Session) Cancel() {
	s.mu.Lock()
	cancel := s.turnCancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *Session) setTurnCancel(cancel context.CancelFunc) {
	s.mu.Lock()
	s.turnCancel = cancel
	s.mu.Unlock()
}

// work is the session's single worker: it processes submitted inputs one at a time until ctx is
// cancelled, then closes the output stream (it is the sole sender) and signals done.
func (s *Session) work(ctx context.Context) {
	defer close(s.out)
	defer close(s.done)
	for {
		select {
		case <-ctx.Done():
			return
		case input := <-s.in:
			s.turn(ctx, input)
		}
	}
}

// turn runs one submitted input: it points the event sink at the output stream and makes the turn
// cancellable on its own (Cancel), then hands it to the runner.
func (s *Session) turn(ctx context.Context, input Input) {
	ctx = WithSink(ctx, s.sink(ctx))
	ctx, cancelTurn := context.WithCancel(ctx)
	s.setTurnCancel(cancelTurn)
	defer func() {
		s.setTurnCancel(nil)
		cancelTurn()
	}()
	_, _ = s.runner.turn(ctx, input) // the outcome travels on TurnEnd
}

// sink returns the event sink for a turn: it forwards to the output stream but never blocks past
// cancellation.
func (s *Session) sink(ctx context.Context) func(Event) {
	return func(e Event) {
		select {
		case s.out <- e:
		case <-ctx.Done():
		}
	}
}
