package agentkit

import (
	"context"
	"errors"
)

// Stop reasons a turn can end with, surfaced on TurnEnd.Err and returned by Once. A stop by the
// turn's wall-clock deadline is ErrTurnTimeout, for a Session, a Once and a sub-agent alike.
var (
	ErrMaxSteps    = errors.New("agentkit: max steps reached")
	ErrTokenLimit  = errors.New("agentkit: token limit reached")
	ErrMaxDepth    = errors.New("agentkit: max sub-agent depth reached")
	ErrMaxSpawns   = errors.New("agentkit: max sub-agent spawns reached")
	ErrTurnTimeout = errors.New("agentkit: turn timed out")
)

// stopReason renders a turn's terminating error as a short, greppable log token (not the raw error
// string), so "turn end" lines aggregate cleanly by outcome.
func stopReason(err error) string {
	switch {
	case err == nil:
		return "answer"
	case errors.Is(err, ErrMaxSteps):
		return "max_steps"
	case errors.Is(err, ErrTokenLimit):
		return "token_limit"
	case errors.Is(err, ErrMaxDepth):
		return "max_depth"
	case errors.Is(err, ErrMaxSpawns):
		return "max_spawns"
	case errors.Is(err, ErrTurnTimeout), errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	default:
		return "error"
	}
}
