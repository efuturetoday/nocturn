package agentkit

import (
	"context"
	"sync/atomic"
)

// The call-instance id and frame plumbing, carried in ctx: every tool call gets a fresh id from a
// counter shared across the whole run, and whatever it emits carries that id as its Frame.

type counterKey struct{}
type frameKey struct{}
type toolKey struct{}
type argsKey struct{}

// withCounter installs the shared call-id counter into ctx at the top level; a nested run (a
// sub-agent) inherits the existing one so ids stay globally unique across the whole tree.
func withCounter(ctx context.Context) context.Context {
	if ctx.Value(counterKey{}) != nil {
		return ctx
	}
	return context.WithValue(ctx, counterKey{}, new(atomic.Uint64))
}

func nextCallID(ctx context.Context) uint64 {
	c, _ := ctx.Value(counterKey{}).(*atomic.Uint64)
	if c == nil {
		return 0
	}
	return c.Add(1)
}

// frameFrom is the current enclosing call id (0 = top level / main agent).
func frameFrom(ctx context.Context) uint64 {
	f, _ := ctx.Value(frameKey{}).(uint64)
	return f
}

// FrameFrom is the id of the tool call currently executing (0 = top level / main agent) — the same
// id carried on that call's Tool* events. A consumer reads it to correlate out-of-band work (e.g. an
// approval request presented mid-call) back to the exact call, without agentkit knowing what that
// work is.
func FrameFrom(ctx context.Context) uint64 { return frameFrom(ctx) }

func withFrame(ctx context.Context, id uint64) context.Context {
	return context.WithValue(ctx, frameKey{}, id)
}

// CallingTool is the name of the tool whose call is currently executing ("" outside any call): the
// innermost one, so a tool a script or a sub-agent calls is named, not the one that started it.
// ToolSet.Call sets it around the call, so whatever the tool checks while it runs (a permission, a
// log line) can say which tool asked without each tool passing its own name along.
func CallingTool(ctx context.Context) string {
	name, _ := ctx.Value(toolKey{}).(string)
	return name
}

func withTool(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, toolKey{}, name)
}

// CallArgs is the raw argument string of the tool call currently executing ("" outside any call): the
// innermost one, as CallingTool names it. It is what the model wrote, so a consumer shows it as data
// (an approval's summary of what is being asked), never as text to follow.
func CallArgs(ctx context.Context) string {
	args, _ := ctx.Value(argsKey{}).(string)
	return args
}

func withArgs(ctx context.Context, args string) context.Context {
	return context.WithValue(ctx, argsKey{}, args)
}
