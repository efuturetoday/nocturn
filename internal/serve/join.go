package serve

import (
	"context"

	"github.com/efuturetoday/nocturn/internal/view"
)

// JoinListCmd requests the pending second-device joins (client → server), codes included.
//
// A bearer is not enough to see them. A join code IS an enrolment — whoever reads one can complete
// the join and walk away with a device — so this is gated on the same capability that guards POST
// /devices. Otherwise an appliance or the local command line, neither of which may enrol anything,
// could read a code and multiply the household anyway, which is exactly what handleEnrol's subset
// test exists to prevent.
type JoinListCmd struct {
	Cmd string `json:"cmd" tstype:"'join.list'"`
}

// JoinList carries the open joins and their codes for a human to relay (server → client).
type JoinList struct {
	Type  string      `json:"type" tstype:"'join.list'"`
	Joins []view.Join `json:"joins"`
}

// joinList renders the open joins for the wire.
func joinList(joins []view.Join) JoinList {
	return JoinList{Type: "join.list", Joins: joins}
}

// join dispatches a join.* action, which only a class that may enrol reaches (domains).
func (c *conn) join(ctx context.Context, cmd string) {
	switch cmd {
	case "join.list":
		c.send(ctx, joinList(view.Joins(c.devices)))
	default:
		c.badRequest(ctx, "unknown action: "+cmd)
	}
}
