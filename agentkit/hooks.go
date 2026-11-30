package agentkit

import "context"

// CallGuard decides whether a tool call may run, from the tool's name. ToolSet.Call asks the guard
// on its ctx before every call; a non-nil error refuses the call and becomes its result. The core
// gives it no meaning: a consumer installs one (agentkit/gate does, from its permission machinery).
//
// It rides the ctx, not the ToolSet, so it cannot be dropped by handing a session a different set:
// every ToolSet.Call under that ctx — the model's, a script's, a sub-agent's — meets it.
type CallGuard func(ctx context.Context, name string) error

type callGuardKey struct{}

// WithCallGuard installs g as the CallGuard for every ToolSet.Call under ctx (replacing any earlier
// one). A nil g removes the guard.
func WithCallGuard(ctx context.Context, g CallGuard) context.Context {
	return context.WithValue(ctx, callGuardKey{}, g)
}

// ResultFilter rewrites what a tool call produced before it goes back to whoever called the tool
// (the model, a script, a parent agent) and into the ToolEnd event. ToolSet.Call applies the filter
// on its ctx after the tool ran. The core gives it no meaning: a consumer installs one, for example to
// redact secrets from every result in one place instead of trusting each tool to do it.
//
// It rides the ctx like CallGuard, so it applies to every ToolSet.Call under that ctx, whichever set
// the call came from. A filter must keep an error an error (and should keep it errors.Is-able),
// unless the error is the consumer's own word that the call did not fail but was set aside (a call
// parked for later), whose result is then the note that says so.
type ResultFilter func(ctx context.Context, name, out string, err error) (string, error)

type resultFilterKey struct{}

// WithResultFilter installs f as the ResultFilter for every ToolSet.Call under ctx (replacing any
// earlier one). A nil f removes the filter.
func WithResultFilter(ctx context.Context, f ResultFilter) context.Context {
	return context.WithValue(ctx, resultFilterKey{}, f)
}

// FilterResult applies the ctx's ResultFilter to a result, or returns it unchanged when there is none.
// ToolSet.Call does this itself; a consumer that calls a Tool directly, outside a ToolSet, calls it so
// the same filter applies there.
func FilterResult(ctx context.Context, name, out string, err error) (string, error) {
	if f, _ := ctx.Value(resultFilterKey{}).(ResultFilter); f != nil {
		return f(ctx, name, out, err)
	}
	return out, err
}

// guardedCall runs tool after the ctx's CallGuard, if any, let it, and passes what it produced through
// the ctx's ResultFilter.
func guardedCall(ctx context.Context, tool Tool, name, args string) (string, error) {
	if g, _ := ctx.Value(callGuardKey{}).(CallGuard); g != nil {
		if err := g(ctx, name); err != nil {
			return "", err
		}
	}
	out, err := tool.Call(ctx, args)
	return FilterResult(ctx, name, out, err)
}
