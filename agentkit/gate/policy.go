package gate

import "context"

// decision is a policy's allow / ask / deny outcome. It is internal — surfaced only through a Ruling
// (built with Allowed / Denied / AskWith), never named by a consumer.
type decision int

const (
	decisionAsk decision = iota
	decisionAllow
	decisionDeny
)

// Recall caps, per Kind, how long an approval MAY be remembered — the policy's ceiling on the human's
// choice. It bounds irreversible actions: a pay/delete Kind can require RecallNever so it is asked
// every single time, no matter what the human picks. (Prefixed because a bare "Always" would collide
// with Scope.Always.)
//
// The zero value is RecallNever — the SAFEST option — so a forgotten Recall fails closed: it asks
// every time rather than silently remembering. Loosening to RecallSession/RecallAlways is explicit.
//
// The order is LOAD-BEARING: values ascend from most restrictive (Never) to least (Always), so
// Check combines the policy ceiling and the human's choice with min() — the more restrictive wins.
// Do not reorder.
type Recall int

const (
	RecallNever   Recall = iota // 0 = never remembered; the grant cache is skipped and it asks every time
	RecallSession               // remembered only this session
	RecallAlways                // remembered durably (the human's Always is honored)
)

// String names a recall: "never", "session" or "always". An unknown value names the narrowest one
// rather than inventing a wider promise for whoever renders it.
func (r Recall) String() string {
	switch r {
	case RecallSession:
		return "session"
	case RecallAlways:
		return "always"
	default:
		return "never"
	}
}

// Ruling is a policy's verdict on an action. Its fields are unexported: build it with Allowed, Denied
// or AskWith so an Ask ALWAYS states its Recall — there is no way to construct an ask that silently
// defaults its remembering.
type Ruling struct {
	decision decision
	recall   Recall
	suggest  []Grant
}

// Allowed runs the action freely — no ask, nothing remembered.
func Allowed() Ruling { return Ruling{decision: decisionAllow} }

// Denied refuses the action.
func Denied() Ruling { return Ruling{decision: decisionDeny} }

// AskWith requires human approval, with recall capping how long an approval may be remembered
// (RecallNever = ask every time, RecallSession = for a while, RecallAlways = durable). suggest are
// the wider grants the human may choose instead of the exact action: what a target means is the
// policy's to know, so the widenings it offers are too.
func AskWith(recall Recall, suggest ...Grant) Ruling {
	return Ruling{decision: decisionAsk, recall: recall, suggest: suggest}
}

// Policy decides whether an action is freely allowed, must be asked, or denied — and for an Ask, the
// Recall ceiling on remembering it. The ctx is the one the action is checked under, so a policy may
// read who the work is for from it; the grant + approval layer sits on top of an Ask.
type Policy interface {
	Decide(ctx context.Context, a Action) Ruling
}

// PolicyFunc adapts a plain function to Policy. Use it for per-Kind control, e.g. return
// AskWith(RecallNever) for an irreversible Kind so it is asked every time.
type PolicyFunc func(context.Context, Action) Ruling

var _ Policy = PolicyFunc(nil)

// Decide calls f.
func (f PolicyFunc) Decide(ctx context.Context, a Action) Ruling { return f(ctx, a) }
