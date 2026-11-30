package serve

import (
	"context"
	"encoding/json"

	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/view"
)

// The permissions a household has already given, and a way to take one back.
//
// Everything else on this wire is about what a workspace is MADE of — its skills, its servers, its
// plugins. This is about what it may DO without asking again, which is the other half of the same
// question and the half that was invisible: the gate asks on a new action and remembers the answer,
// and remembering is where authority quietly accumulates. A grant given for a reason nobody wrote
// down outlives the reason.
//
// Both actions take `manage`. Listing is not merely reading an inventory — the set of hosts a
// household approved says what it does — and revoking is a change to what the assistant may do.

// GrantListCmd requests a workspace's standing approvals (client → server).
type GrantListCmd struct {
	Cmd string `json:"cmd" tstype:"'grant.list'"`
	Ws  string `json:"ws"`
}

// GrantForgetCmd drops one rule of a chat column (client → server): the one at Node and Target, of
// every chat (Chat "") or of the one chat a timed rule holds for.
type GrantForgetCmd struct {
	Cmd    string `json:"cmd" tstype:"'grant.forget'"`
	Ws     string `json:"ws"`
	Node   string `json:"node"`
	Target string `json:"target,omitempty"`
	Chat   string `json:"chat,omitempty"`
}

// GrantList answers grant.list, and is broadcast after a revocation (server → client).
type GrantList struct {
	Type  string       `json:"type" tstype:"'grant.list'"`
	Ws    string       `json:"ws"`
	Items []view.Grant `json:"items"`
}

// grantCmd dispatches a grant.* action.
func (c *conn) grantCmd(ctx context.Context, cmd string, data []byte) {
	if !c.can.manage {
		c.badRequest(ctx, "this device may not review the household's permissions")
		return
	}

	switch cmd {
	case "grant.list":
		var m GrantListCmd
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad grant.list")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		c.send(ctx, grantList(ws))

	case "grant.forget":
		var m GrantForgetCmd
		if err := json.Unmarshal(data, &m); err != nil || m.Node == "" {
			c.badRequest(ctx, "bad grant.forget")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		holder := permtree.Chat
		if m.Chat != "" {
			holder = permtree.InChat(m.Chat)
		}
		// A rule that was not there is not an error: two devices revoking the same one is an
		// ordinary race, and the answer both should get is the list without it.
		had, err := ws.Permissions().Forget(m.Node, m.Target, holder)
		switch {
		case err != nil:
			c.log.Error("could not revoke a standing permission", "ws", ws.Name(), "node", m.Node, "err", err)
			c.badRequest(ctx, "could not revoke it: "+err.Error())
			return
		case had:
			c.log.Info("revoked a standing permission",
				"ws", ws.Name(), "node", m.Node, "target", m.Target, "holder", holder)
		}
		// To everyone, not just here: a permission is household state, and a second device showing a
		// grant that no longer exists would offer to revoke nothing.
		c.hub.broadcast(grantList(ws))

	default:
		c.badRequest(ctx, "unknown action: "+cmd)
	}
}

// grantList renders a workspace's standing approvals.
func grantList(ws standingGrants) GrantList {
	return GrantList{Type: "grant.list", Ws: ws.Name(), Items: view.Grants(ws.Permissions())}
}
