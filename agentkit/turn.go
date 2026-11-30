package agentkit

import (
	"cmp"
	"context"
	"errors"
)

// runner runs turns over one transcript, and is the part Session and Once share: it puts the turn's
// guards on ctx, records the input, resolves what the turn is handed, drives the agent loop, records
// what it produced and persists it, bracketed by TurnStart and TurnEnd. Session adds the input
// queue, the event stream and cancellation around it; Once runs it a single time.
type runner struct {
	cfg     config
	loop    agentLoop
	history *transcript
}

// newRunner applies opts and loads the persisted history, if a store is configured.
func newRunner(llm LLM, opts []Option) *runner {
	cfg := newConfig(opts)
	return &runner{
		cfg:     cfg,
		loop:    agentLoop{llm: llm, maxSteps: cfg.maxSteps, tokenizer: cfg.tokenizer, log: cfg.log},
		history: openTranscript(cfg.store, cfg.id, cfg.log),
	}
}

// turn runs one turn over input and returns its final answer and stop error. It does NOT install an
// event sink: Session puts its own on ctx first, and Once keeps the caller's so a sub-agent streams
// to its parent.
//
// A turn stopped by its wall-clock deadline reports ErrTurnTimeout, not the bare "context canceled"
// the aborted model or tool call bubbled up. That holds for a nested run too: a sub-agent stopped by
// the parent's remaining time names it in its own TurnEnd and in the tool result its parent gets.
func (r *runner) turn(ctx context.Context, in Input) (string, error) {
	ctx, cancel := r.decorate(ctx, in)
	defer cancel()

	Emit(ctx, TurnStart{})
	r.history.append(in.Message())
	v := r.cfg.view()
	answer, produced, total, err := r.run(ctx, v)
	if err != nil && errors.Is(context.Cause(ctx), ErrTurnTimeout) {
		err = ErrTurnTimeout
	}
	r.history.append(produced...)
	r.history.persist()
	Emit(ctx, TurnEnd{Err: err, Tokens: total})
	return answer, err
}

// run is the turn's loop over the history as the model is sent it: the system prompt in front, the
// images it is shown loaded (config.images).
func (r *runner) run(ctx context.Context, v turnView) (string, []Message, TokenCount, error) {
	conv, err := r.cfg.images(ctx, v.conversation(r.history.snapshot()))
	if err != nil {
		return "", nil, TokenCount{}, err
	}
	if conv, err = r.cfg.recordings(ctx, conv); err != nil {
		return "", nil, TokenCount{}, err
	}
	return r.loop.run(ctx, v.tools, conv)
}

// decorate installs the per-run ctx state: the call-id counter, the token budget, the spawn limits,
// the model and reasoning effort, and the pausable timeout. Each is inherit-if-present, so an
// embedded sub-agent run reuses the outer session's counter, budget, spawn pool and remaining time
// rather than starting fresh, and runs on the outer model and effort unless it names its own. The
// input's model and effort win over the session's.
func (r *runner) decorate(ctx context.Context, in Input) (context.Context, context.CancelFunc) {
	ctx = withCounter(ctx)
	ctx = withPausedClock(ctx)
	ctx = withTokenBudget(ctx, r.cfg.tokenLimit)
	ctx = withSpawnLimits(ctx, r.cfg.maxDepth, r.cfg.maxSpawns)
	ctx = withEffort(ctx, cmp.Or(in.Effort, ask(r.cfg.effortFn)))
	ctx = withModel(ctx, cmp.Or(in.Model, ask(r.cfg.modelFn)))
	return withTimeout(ctx, r.cfg.timeout)
}

// ask evaluates a per-turn setting, the zero value when none was configured.
func ask[T any](fn func() T) T {
	var zero T
	if fn == nil {
		return zero
	}
	return fn()
}

// Once runs a throwaway session for a single input and returns its final answer — the synchronous
// convenience over Submit/Subscribe (events still stream to the ctx sink if one is attached). It is
// the primitive an agent firing or a sub-agent tool builds on. Because the guards on ctx are
// inherit-if-present and Once keeps the caller's sink, a sub-agent's Once inherits the parent's
// budget, spawn pool and call-id counter and streams to the parent's event sink. Pass WithStore to
// persist the transcript.
//
// The input is text: a one-shot's model and effort are its options (WithModel, WithEffort), since it
// runs exactly once.
func Once(ctx context.Context, llm LLM, input string, opts ...Option) (string, error) {
	return newRunner(llm, opts).turn(ctx, Input{Text: input})
}
