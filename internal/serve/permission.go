package serve

import (
	"context"
	"encoding/json"
	"time"

	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/view"
)

// The permission tree, read and edited from the app (ADR-29): the same tree, the same rules and the
// same validation the terminal has (`nocturn perms`, the inspector).
//
// Every action takes `manage`: the tree is what the household's assistant may do, and a rule set here is
// the owner's own, the only way to allow anything for an agent, a remote device or voice. A device
// without `manage` has no way to change it, and no way to read it.

// PermissionTreeCmd requests a workspace's tree (client → server): every holder the tree has a column
// for, a paired agent device's among them (workspace.PermissionView).
type PermissionTreeCmd struct {
	Cmd string `json:"cmd" tstype:"'permission.tree'"`
	Ws  string `json:"ws"`
}

// PermissionSetCmd sets the owner's rule for one holder at one place (client → server), replacing the
// one there. Node is a tool, a secret or a group ("builtin/http_read", "mcp/portainer"); Target a
// pattern under a tool that takes targets, which is how a pattern is added. Allow on such a tool
// covers no target: "*" is the explicit way to allow every one, and the reply says so. Lock keeps
// answers from allowing there and below; a lock holds ask or off. Only the owner sets allow for an
// agent, a remote device or voice, and a chat's own column is not one to set.
type PermissionSetCmd struct {
	Cmd    string    `json:"cmd" tstype:"'permission.set'"`
	Ws     string    `json:"ws"`
	Holder string    `json:"holder"`
	Node   string    `json:"node"`
	Target string    `json:"target,omitempty"`
	Cell   view.Cell `json:"cell"`
	Lock   bool      `json:"lock,omitempty"`
}

// PermissionClearCmd drops the stored rule of one holder at one place (client → server): what lies
// above decides again. It is how a target pattern is removed from a column, and a lock lifted. A rule
// that was not there is not an error.
type PermissionClearCmd struct {
	Cmd    string `json:"cmd" tstype:"'permission.clear'"`
	Ws     string `json:"ws"`
	Holder string `json:"holder"`
	Node   string `json:"node"`
	Target string `json:"target,omitempty"`
}

// PermissionEndCmd ends the timed grant one chat holds at a place (client → server): the next call
// there asks again.
type PermissionEndCmd struct {
	Cmd    string `json:"cmd" tstype:"'permission.end'"`
	Ws     string `json:"ws"`
	Chat   string `json:"chat"`
	Node   string `json:"node"`
	Target string `json:"target,omitempty"`
}

// PermissionTreeReply is a workspace's tree (server → client), replying to permission.tree.
type PermissionTreeReply struct {
	Type string              `json:"type" tstype:"'permission.tree'"`
	Ws   string              `json:"ws"`
	Tree view.PermissionTree `json:"tree"`
}

// PermissionSaved answers permission.set (server → client) with the rule as stored, and a warning when
// the cell does not mean what it seems to.
type PermissionSaved struct {
	Type string              `json:"type" tstype:"'permission.saved'"`
	Ws   string              `json:"ws"`
	Rule view.PermissionRule `json:"rule"`
	Warn string              `json:"warn,omitempty"`
}

// PermissionChanged is broadcast to every device when a workspace's tree changed by an edit here
// (server → client). It carries no payload: the client asks for the tree again, so devices converge on
// the daemon's.
type PermissionChanged struct {
	Type string `json:"type" tstype:"'permission.changed'"`
	Ws   string `json:"ws"`
}

// permissionCmd dispatches a permission.* action.
func (c *conn) permissionCmd(ctx context.Context, cmd string, data []byte) {
	if !c.can.manage {
		c.badRequest(ctx, "this device may not review or change the household's permissions")
		return
	}
	switch cmd {
	case "permission.tree":
		var m PermissionTreeCmd
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad permission.tree")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		v, err := ws.PermissionView(time.Now())
		if err != nil {
			c.failed(ctx, "permission.tree", err)
			return
		}
		c.send(ctx, PermissionTreeReply{Type: "permission.tree", Ws: m.Ws, Tree: view.PermissionTreeOf(v)})

	case "permission.set":
		var m PermissionSetCmd
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad permission.set")
			return
		}
		cell, ok := view.CellOf(m.Cell)
		if !ok {
			c.badRequest(ctx, "permission.set: cell must be allow, ask or off")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		r, warn, err := ws.Permissions().SetRule(permtree.Holder(m.Holder), m.Node, m.Target, cell, m.Lock)
		if err != nil {
			c.badRequest(ctx, "permission.set: "+err.Error())
			return
		}
		c.log.Info("permission set", "ws", m.Ws, "holder", r.Holder, "node", r.Node, "target", r.Target, "cell", r.Cell, "locked", r.Locked)
		c.send(ctx, PermissionSaved{Type: "permission.saved", Ws: m.Ws, Rule: view.PermissionRuleOf(r), Warn: warn})
		c.hub.broadcast(PermissionChanged{Type: "permission.changed", Ws: m.Ws})

	case "permission.clear":
		var m PermissionClearCmd
		if err := json.Unmarshal(data, &m); err != nil || m.Node == "" {
			c.badRequest(ctx, "bad permission.clear")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		had, err := ws.Permissions().ClearRule(permtree.Holder(m.Holder), m.Node, m.Target)
		if err != nil {
			c.badRequest(ctx, "permission.clear: "+err.Error())
			return
		}
		if had {
			c.log.Info("permission cleared", "ws", m.Ws, "holder", m.Holder, "node", m.Node, "target", m.Target)
		}
		c.hub.broadcast(PermissionChanged{Type: "permission.changed", Ws: m.Ws})

	case "permission.end":
		var m PermissionEndCmd
		if err := json.Unmarshal(data, &m); err != nil || m.Node == "" || m.Chat == "" {
			c.badRequest(ctx, "bad permission.end")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		had, err := ws.Permissions().Forget(m.Node, m.Target, permtree.InChat(m.Chat))
		if err != nil {
			c.badRequest(ctx, "permission.end: "+err.Error())
			return
		}
		if had {
			c.log.Info("timed permission ended", "ws", m.Ws, "chat", m.Chat, "node", m.Node, "target", m.Target)
		}
		c.hub.broadcast(PermissionChanged{Type: "permission.changed", Ws: m.Ws})

	default:
		c.badRequest(ctx, "unknown action: "+cmd)
	}
}
