package gate

import (
	"context"

	"github.com/efuturetoday/nocturn/agentkit"
)

// Wrap decorates a tool so every call is gated on its name (Action{Kind: name}) before it runs.
//
// A call through agentkit.ToolSet.Call needs no Wrap: With installs the same name check as the ctx's
// CallGuard. Wrap is for a consumer that calls a Tool directly, outside a ToolSet. A tool that
// reaches a runtime target — a host, a path — calls Check itself with that Target as well.
func Wrap(t agentkit.Tool) agentkit.Tool { return gated{t} }

// gated is a tool whose Call is gated on the tool name.
type gated struct {
	agentkit.Tool
}

func (g gated) Call(ctx context.Context, args string) (string, error) {
	if err := Check(ctx, Action{Tool: g.Spec().Name, Kind: g.Spec().Name}); err != nil {
		return "", err
	}
	return g.Tool.Call(ctx, args)
}
