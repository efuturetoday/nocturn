package workspace

import (
	"context"
	"errors"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/permtree"
)

// This file is what a workspace exposes to remote agents — MCP clients such as Claude — and how a
// call from one runs. A remote device is a column of the permission tree of its own, Remote(device),
// and has nothing by default: it is offered what the owner set for it, and an answer never sets
// Allow there.

// ErrNotExposed means the workspace exposes no tools to the remote device: its column offers none.
var ErrNotExposed = errors.New("this workspace exposes no tools to this remote agent")

// RemoteTools lists the tools this workspace exposes to the remote device, sorted by name; ok is
// false when it exposes none.
func (w *Workspace) RemoteTools(device string) ([]agentkit.ToolSpec, bool) {
	cage, err := w.cage(permtree.Remote(device))
	if err != nil || len(cage) == 0 {
		return nil, false
	}
	return cage.Specs(), true
}

// CallRemote runs one exposed tool for a remote device and returns what it produced.
//
// The call is decided in the device's column: an Ask is asked of a person, out of band, every time,
// and its result passes the leak scanner like every tool result. A tool the device is not offered
// answers with the ones it is.
func (w *Workspace) CallRemote(ctx context.Context, device, name, args string) (string, error) {
	h := permtree.Remote(device)
	cage, err := w.cage(h)
	if err != nil {
		return "", err
	}
	if len(cage) == 0 {
		return "", ErrNotExposed
	}
	ctx = permtree.WithHolder(ctx, h)
	ctx = gate.With(ctx, w.perms, w.perms, w.approver)
	ctx = gate.WithLogger(ctx, agentkit.SlogLogger(w.log.With("component", "remote")))
	ctx = agentkit.WithResultFilter(ctx, w.sec.scanner.RedactResult)
	return cage.Call(ctx, name, args)
}

// cage is holder h's cage of the current snapshot (Permissions.cage).
func (w *Workspace) cage(h permtree.Holder) (agentkit.ToolSet, error) {
	return w.perms.cage(w.snapshot(), h)
}
