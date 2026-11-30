package tui

import (
	"context"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/agent"
	"github.com/efuturetoday/nocturn/internal/tools"
	"github.com/efuturetoday/nocturn/internal/view"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// The terminal names what it uses of a workspace rather than taking the whole composition root. The
// workspace serves the daemon, the CLI and this UI, and most of what it offers (devices, work items,
// MCP accounts, reloads) means nothing to a screen. Naming the slice keeps that visible, and lets the
// workspace view be built and tested against a fake.

// Conversations is what the chat itself drives: the two stores of transcripts, and the agents a
// person can fire by hand.
type Conversations interface {
	// Chats is both stores of transcripts: Manager selects one by kind, "agent" for agent runs,
	// anything else for user chats.
	Chats() *workspace.Chats
	Agents() []agent.Agent
	FireAgent(ctx context.Context, name string, start agentkit.Input) (string, error)
}

// Workspace is what the UI drives once the Opener has produced it. Close is here because the UI owns
// the workspace's lifetime from then on: it closes it on the way out.
//
// The workspace view reads view.Inspectable: what it shows is the overview internal/view computes for
// every surface, so the terminal names no reads of its own for it.
type Workspace interface {
	Conversations
	view.Inspectable
	Close()
}

// EventSource is where a Feed registers its sinks. Separate from Workspace because it is used at a
// different time, by a different caller: the opener attaches the feed before the UI has the
// workspace at all.
type EventSource interface {
	Chats() *workspace.Chats
	OnNotification(fn func(tools.Notification))
}

var (
	_ Workspace   = (*workspace.Workspace)(nil)
	_ EventSource = (*workspace.Workspace)(nil)
)
