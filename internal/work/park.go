package work

import (
	"context"
	"errors"
	"fmt"
)

// Parked is what an approver returns instead of an answer when it parked the call as a draft for the
// owner: the call does not run now, and the item says what became of it.
type Parked struct {
	// ID is the draft's item.
	ID string
}

func (p *Parked) Error() string { return "work: parked for the owner as " + p.ID }

// ParkedNote is the result the model gets for a parked call. It is the host's words, never the
// model's: the call did not run, the owner's answer comes later as a message of its own, and the run
// goes on with the rest of its task.
func ParkedNote(id string) string {
	return fmt.Sprintf("Not done yet: the owner reviews this call first (work item %s). Their answer comes in a "+
		"later message — the call ran as drafted, ran as they changed it, was sent back with what they want "+
		"instead, or was refused. Go on with the rest of your task and do not make this call again.", id)
}

// ParkedResult is a ResultFilter step: a call whose gate parked it ends with ParkedNote as its
// result rather than as an error, since it did not fail — it waits. Any other result is next's.
func ParkedResult(next func(ctx context.Context, name, out string, err error) (string, error)) func(ctx context.Context, name, out string, err error) (string, error) {
	return func(ctx context.Context, name, out string, err error) (string, error) {
		if p, ok := errors.AsType[*Parked](err); ok {
			return ParkedNote(p.ID), nil
		}
		if next == nil {
			return out, err
		}
		return next(ctx, name, out, err)
	}
}
