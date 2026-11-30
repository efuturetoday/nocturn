package gate

import (
	"context"
	"errors"
	"fmt"

	"github.com/efuturetoday/nocturn/agentkit"
)

// ErrDenied is the umbrella "not permitted" error: every deny below wraps it, so
// errors.Is(err, ErrDenied) still matches any denial. The reason-specific sentinels let a caller
// branch on WHY — e.g. an unattended deny might be retried attended, a policy deny never should. The
// error is surfaced to the model as the tool result, so the model adjusts instead of the turn crashing.
var ErrDenied = errors.New("gate: denied")

// Reason-specific denials, each wrapping ErrDenied:
var (
	// ErrDeniedPolicy — the policy returned Deny for this action.
	ErrDeniedPolicy = fmt.Errorf("policy deny: %w", ErrDenied)
	// ErrDeniedUnattended — an Ask with no covering grant and no approver (a fired/background agent
	// has no human to approve), so it fails closed.
	ErrDeniedUnattended = fmt.Errorf("unattended, no approver: %w", ErrDenied)
	// ErrDeniedDeclined — a human was asked and declined.
	ErrDeniedDeclined = fmt.Errorf("declined by human: %w", ErrDenied)
	// ErrDeniedUnconfigured — Check ran on a ctx with no permission machinery (or machinery without
	// a Policy). That is a wiring mistake, so it fails closed: a forgotten install must never mean
	// "everything is allowed". Run ungated on purpose with Open.
	ErrDeniedUnconfigured = fmt.Errorf("no permission machinery installed: %w", ErrDenied)
)

type permsKey struct{}
type gateLogKey struct{}

// perms is the installed machinery, carried in ctx.
type perms struct {
	policy   Policy
	grants   Grants
	approver Approver
}

// With installs the permission machinery into ctx: a Policy, a Grants store and an Approver (nil =
// unattended). The Policy is required; a nil one denies every action (ErrDeniedUnconfigured). It
// flows to nested tool calls and sub-agents through ctx, so one install covers the whole tree; a
// nested run inherits it and cannot widen it (only a human, via the Approver, widens).
//
// It also installs the name check as agentkit's CallGuard: every ToolSet.Call under ctx is gated on
// the tool's name (Action{Kind: name}) before the tool runs, whichever set the call came from. A tool
// that reaches a runtime target (a host, a path) calls Check itself with that Target as well.
func With(ctx context.Context, p Policy, g Grants, a Approver) context.Context {
	ctx = context.WithValue(ctx, permsKey{}, &perms{policy: p, grants: g, approver: a})
	return agentkit.WithCallGuard(ctx, checkName)
}

// checkName is the CallGuard With installs: a call is an action of the tool's name, with no target.
func checkName(ctx context.Context, name string) error {
	return Check(ctx, Action{Tool: name, Kind: name})
}

// allowAll is the policy Open installs.
var allowAll = PolicyFunc(func(context.Context, Action) Ruling { return Allowed() })

// Open installs machinery that allows every action: the explicit way to run ungated, for tests,
// examples and consumers that do their own gating. Without it (or With), Check denies.
func Open(ctx context.Context) context.Context {
	return With(ctx, allowAll, nil, nil)
}

// WithLogger installs the logger that Check traces every decision through — kept separate from With
// so the permission signature stays stable. A nil logger (the default when unset) traces nothing.
func WithLogger(ctx context.Context, log agentkit.Logger) context.Context {
	return context.WithValue(ctx, gateLogKey{}, log)
}

// loggerFrom returns the installed gate logger, or a no-op when none is set.
func loggerFrom(ctx context.Context) agentkit.Logger {
	if l, ok := ctx.Value(gateLogKey{}).(agentkit.Logger); ok && l != nil {
		return l
	}
	return agentkit.NopLogger()
}

func from(ctx context.Context) *perms {
	p, _ := ctx.Value(permsKey{}).(*perms)
	return p
}

// Check gates one action against the installed machinery:
//
//	Policy Allow -> nil
//	Policy Deny  -> ErrDenied
//	Policy Ask   -> a covering Grant passes; else the Approver is asked out-of-band (the turn's
//	                wall-clock is paused via agentkit.Pause while the human decides) and the answer is
//	                remembered at the more restrictive of the policy's Recall and the human's choice.
//
// No machinery in ctx, or machinery without a Policy, = ErrDeniedUnconfigured: gating fails closed,
// and running ungated is the explicit choice Open makes. A tool calls Check before a targeted action
// (Action{Kind: "net", Target: host}); the name check every ToolSet.Call meets is Check of the tool's
// name. What a target pattern means, and which wider grants a human may pick instead, are the
// policy's: it knows the targets, and offers the widenings with its Ask (AskWith). An empty a.Tool is
// the calling tool's name from the ctx.
func Check(ctx context.Context, a Action) error {
	if a.Tool == "" {
		a.Tool = agentkit.CallingTool(ctx)
	}
	// Decision tracing: every allow/deny/ask/remember is logged so the human-in-the-loop core is not
	// a black box. Only the action's Tool/Kind/Target (never any secret) reach the log.
	lg := loggerFrom(ctx).WithContext(ctx).With("component", "gate", "tool", a.Tool, "kind", a.Kind, "target", a.Target)

	p := from(ctx)
	if p == nil || p.policy == nil {
		lg.Error("gate deny", "reason", "unconfigured") // a wiring mistake, not a decision
		return ErrDeniedUnconfigured
	}
	ruling := p.policy.Decide(ctx, a)
	switch ruling.decision {
	case decisionAllow:
		lg.Debug("gate allow", "source", "policy")
		return nil
	case decisionDeny:
		lg.Warn("gate deny", "reason", "policy")
		return ErrDeniedPolicy
	}

	// Ask. A standing grant covers it — unless this Kind is never remembered, in which case the cache
	// is skipped and a human must approve every time.
	if ruling.recall != RecallNever && p.grants != nil && p.grants.Allowed(ctx, a) {
		lg.Debug("gate allow", "source", "grant")
		return nil
	}
	if p.approver == nil {
		lg.Warn("gate deny", "reason", "unattended") // no human to approve — fail closed
		return ErrDeniedUnattended
	}

	lg.Debug("gate ask", "recall", ruling.recall)
	resume := agentkit.Pause(ctx) // a human deciding must not consume the turn's wall-clock
	// The ceiling goes WITH the question. An approver that does not know it offers answers this
	// function then quietly narrows, which is how a person comes to believe they settled something
	// once and for all and gets asked again tomorrow.
	approved, g, chosen, err := p.approver.Ask(ctx, a, ruling.recall, ruling.suggest)
	resume()
	if err != nil {
		lg.Warn("gate deny", "reason", "approver-error", "err", err)
		return fmt.Errorf("gate: approver: %w", err)
	}
	if !approved {
		lg.Warn("gate deny", "reason", "declined")
		return ErrDeniedDeclined
	}

	// Remember the (possibly widened) grant at the more restrictive of the policy's ceiling and the
	// human's choice; RecallNever means don't remember (asks again next time). The approver was told
	// the ceiling, so this min is belt and braces: it keeps a third-party implementation that ignores
	// it from widening the policy, and it is why ignoring the ceiling is a honesty bug rather than a
	// security one.
	if effective := min(ruling.recall, chosen); effective != RecallNever && p.grants != nil {
		if err := p.grants.Remember(ctx, a, g, effective); err != nil {
			// The human said yes to this call, and it runs; only the remembering failed, so the next
			// one asks again. Loud, because a person believes they settled it.
			lg.Error("gate grant not remembered", "grant_target", g.Target, "recall", effective, "err", err)
		} else {
			lg.Info("gate grant remembered", "grant_target", g.Target, "recall", effective)
		}
	}
	lg.Debug("gate allow", "source", "approved")
	return nil
}
