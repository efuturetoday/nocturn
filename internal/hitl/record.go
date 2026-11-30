package hitl

import (
	"errors"

	"github.com/efuturetoday/nocturn/agentkit/gate"
)

// Outcome is how an ask ended.
type Outcome string

const (
	// Once allowed the one call and remembered nothing.
	Once Outcome = "once"
	// Timed allowed it and remembered the answer for a while, in that chat.
	Timed Outcome = "timed"
	// Always allowed it and remembered the answer.
	Always Outcome = "always"
	// Denied is a person's no.
	Denied Outcome = "denied"
	// Expired is nobody answering in time.
	Expired Outcome = "expired"
	// Cancelled is the turn that asked being torn down first.
	Cancelled Outcome = "cancelled"
)

// OutcomeOf is how an ask ended, from what the approver returned.
func OutcomeOf(approved bool, recall gate.Recall, err error) Outcome {
	switch {
	case errors.Is(err, ErrApprovalTimeout):
		return Expired
	case err != nil:
		return Cancelled
	case !approved:
		return Denied
	case recall == gate.RecallAlways:
		return Always
	case recall == gate.RecallSession:
		return Timed
	default:
		return Once
	}
}

// Answered reports whether a person answered, yes or no; an ask nobody answered is still to be seen.
func (o Outcome) Answered() bool { return o != Expired && o != Cancelled }

// RecordKind is the kind a Record is kept under in a workspace's inbox.
const RecordKind = "approval"

// Record is an ask that ended, as it is kept: whom the call was for and the device it came from, the
// tool, the gate's Kind and
// Target, the secret's alias when one was asked for, a summary of the call's arguments (the model's
// words, data only), how it ended, and the target a yes was remembered for when it was remembered.
type Record struct {
	Holder     string  `json:"holder,omitempty"`
	Device     string  `json:"device,omitempty"`
	Tool       string  `json:"tool,omitempty"`
	Kind       string  `json:"kind"`
	Target     string  `json:"target,omitempty"`
	Secret     string  `json:"secret,omitempty"`
	Args       string  `json:"args,omitempty"`
	Cost       float64 `json:"cost,omitempty"`
	Outcome    Outcome `json:"outcome"`
	Remembered string  `json:"remembered,omitempty"`
}

// RecordOf is the record of an ask of act, presented with d and args, that ended as the approver
// returned (approved, the grant, how long it is remembered, err).
func RecordOf(d Detail, act gate.Action, args string, approved bool, g gate.Grant, recall gate.Recall, err error) Record {
	r := Record{
		Holder: d.Holder, Device: d.Device, Tool: act.Tool, Kind: act.Kind, Target: act.Target, Secret: d.Secret, Args: args, Cost: d.Cost,
		Outcome: OutcomeOf(approved, recall, err),
	}
	if approved && recall != gate.RecallNever {
		r.Remembered = g.Target
	}
	return r
}
