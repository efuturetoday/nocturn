package serve

import (
	"context"
	"encoding/json"

	"github.com/efuturetoday/nocturn/internal/view"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// WorkspaceListCmd requests the daemon's workspaces (client → server).
type WorkspaceListCmd struct {
	Cmd string `json:"cmd" tstype:"'workspace.list'"`
}

// WorkspaceCreateCmd adds a workspace (client → server). Name is its identity — a directory, the input
// to its vault key, the ws field on every later command — and Title is only what to show.
type WorkspaceCreateCmd struct {
	Cmd   string `json:"cmd" tstype:"'workspace.create'"`
	Name  string `json:"name"`
	Title string `json:"title,omitempty"`
}

// WorkspaceRenameCmd changes a workspace's DISPLAY name. The identity is untouched: renaming the folder
// would re-key its vault and every plugin/MCP shard into unreadability — see workspace.Workspace.SetTitle.
type WorkspaceRenameCmd struct {
	Cmd   string `json:"cmd" tstype:"'workspace.rename'"`
	Name  string `json:"name"`
	Title string `json:"title"`
}

// WorkspaceDeleteCmd closes a workspace and moves its directory to the trash (client → server).
type WorkspaceDeleteCmd struct {
	Cmd  string `json:"cmd" tstype:"'workspace.delete'"`
	Name string `json:"name"`
}

// WorkspaceList carries the daemon's workspaces (server → client).
type WorkspaceList struct {
	Type  string           `json:"type" tstype:"'workspace.list'"`
	Items []view.Workspace `json:"items"`
}

// workspaceCmd dispatches a workspace.* action.
//
// Listing is ungated — which workspaces exist is context, and every paired device already addresses
// one on every chat command. Changing the set is not: it takes `manage`, which an appliance does not
// have (see capability.go).
func (c *conn) workspaceCmd(ctx context.Context, cmd string, data []byte) {
	switch cmd {
	case "workspace.list":
		c.sendWorkspaces(ctx)
		return
	}

	if !c.can.manage {
		c.badRequest(ctx, "this device may not manage the household's workspaces")
		return
	}

	switch cmd {
	case "workspace.create":
		var m WorkspaceCreateCmd
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad workspace.create")
			return
		}
		if _, err := c.spaces.Create(m.Name, m.Title); err != nil {
			c.badRequest(ctx, err.Error())
			return
		}
		c.log.Info("workspace created", "ws", m.Name)
	case "workspace.rename":
		var m WorkspaceRenameCmd
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad workspace.rename")
			return
		}
		if err := c.spaces.SetTitle(m.Name, m.Title); err != nil {
			c.badRequest(ctx, err.Error())
			return
		}
	case "workspace.reload":
		var m WorkspaceReloadCmd
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad workspace.reload")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		c.reload(ws)
		return // the lists come from the reload; the workspace set did not change

	case "workspace.delete":
		var m WorkspaceDeleteCmd
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad workspace.delete")
			return
		}
		if err := c.spaces.Delete(m.Name); err != nil {
			c.badRequest(ctx, err.Error())
			return
		}
		c.log.Info("workspace deleted", "ws", m.Name)
	default:
		c.badRequest(ctx, "unknown action: "+cmd)
		return
	}

	// Broadcast rather than answer: the set is daemon-wide, so every attached device converges on it
	// instead of the one that asked learning about a change the others do not see. Same shape as
	// device.forget.
	c.hub.broadcast(workspaceList(c.spaces))
}

// sendWorkspaces answers this connection with the current set.
func (c *conn) sendWorkspaces(ctx context.Context) {
	c.send(ctx, workspaceList(c.spaces))
}

// workspaceList renders the registry for the wire.
func workspaceList(spaces *workspace.Registry) WorkspaceList {
	return WorkspaceList{Type: "workspace.list", Items: view.Workspaces(spaces.Snapshot())}
}
