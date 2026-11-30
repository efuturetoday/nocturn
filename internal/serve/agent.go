package serve

import (
	"context"
	"encoding/json"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/agent"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/view"
)

// ── client → server (cmd) ────────────────────────────────────────────────────

// AgentListCmd requests a workspace's declared-agent roster (the declarations, not their runs — runs are
// chats, listed via chat.list with kind:"agent").
type AgentListCmd struct {
	Cmd string `json:"cmd" tstype:"'agent.list'"`
	Ws  string `json:"ws"`
}

// AgentFireCmd triggers an agent run now. Task defaults to the scheduled prompt when empty. It is
// fire-and-forget: no reply — the run appears via chat.activity and streams over the agent-kind chat
// events, openable by chat.open with kind:"agent".
type AgentFireCmd struct {
	Cmd  string `json:"cmd" tstype:"'agent.fire'"`
	Ws   string `json:"ws"`
	Name string `json:"name"`
	Task string `json:"task,omitempty"`
}

// AgentStopCmd aborts the named agent's running runs (client → server). It is fire-and-forget like
// agent.fire: each run ends with the cancellation as its outcome, which reaches the lists through
// chat.activity, and the agent runs again when it next fires. Stopping an agent that is not running is
// not an error.
type AgentStopCmd struct {
	Cmd  string `json:"cmd" tstype:"'agent.stop'"`
	Ws   string `json:"ws"`
	Name string `json:"name"`
}

// AgentRequestCmd asks what an agent's tools: requests beside what its column of the permission tree
// holds (client → server). It takes `manage`.
type AgentRequestCmd struct {
	Cmd  string `json:"cmd" tstype:"'agent.request'"`
	Ws   string `json:"ws"`
	Name string `json:"name"`
}

// AgentAcceptCmd accepts an agent's request (client → server): what it asks for becomes its column,
// each tool with the cell the request proposes (Proposed), or the one named in Cells for that tool
// (allow, ask or off; off refuses it for good). A tool in Cells the agent did not request is refused and
// nothing is stored. It sets what the agent may do unattended, so it takes `manage`; the cells after
// that are changed with permission.set.
type AgentAcceptCmd struct {
	Cmd   string               `json:"cmd" tstype:"'agent.accept'"`
	Ws    string               `json:"ws"`
	Name  string               `json:"name"`
	Cells map[string]view.Cell `json:"cells,omitempty"`
}

// ── server → client (type) ───────────────────────────────────────────────────

// AgentRequestInfo is an agent's request beside what it has (server → client), replying to
// agent.request and broadcast when the request was accepted.
type AgentRequestInfo struct {
	Type    string            `json:"type" tstype:"'agent.request'"`
	Ws      string            `json:"ws"`
	Request view.AgentRequest `json:"request"`
}

// AgentList is a workspace's declared-agent roster, replying to agent.list.
type AgentList struct {
	Type   string       `json:"type" tstype:"'agent.list'"`
	Ws     string       `json:"ws"`
	Agents []view.Agent `json:"agents"`
}

// defaultAgentTask is the prompt a fired agent gets when the caller supplies none — the same one the
// cron scheduler uses, so a manual fire behaves like a scheduled one.
const defaultAgentTask = "Run your scheduled task now."

// agentCmd dispatches an agent.* action.
func (c *conn) agentCmd(ctx context.Context, cmd string, data []byte) {
	switch cmd {
	case "agent.list":
		var m AgentListCmd
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad agent.list")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		c.send(ctx, AgentList{Type: "agent.list", Ws: m.Ws, Agents: view.Agents(ws, time.Now())})
	case "agent.fire":
		var m AgentFireCmd
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad agent.fire")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		task := m.Task
		if task == "" {
			task = defaultAgentTask
		}
		// Fire-and-forget: FireAgent does not carry ctx into the run (the manager opens it on its own
		// background ctx), so the run survives this connection. A start-time error (unknown agent) is
		// reported; the run's own outcome surfaces via chat.activity + the agent-kind stream.
		start := agentkit.Input{Context: task, ContextLabel: agent.StartedBy("by you")}
		if _, err := ws.FireAgent(ctx, m.Name, start); err != nil {
			c.failed(ctx, "agent.fire", err)
		}
	case "agent.stop":
		var m AgentStopCmd
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad agent.stop")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		if _, err := ws.StopAgent(m.Name); err != nil {
			c.failed(ctx, "agent.stop", err)
		}
	case "agent.request":
		var m AgentRequestCmd
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad agent.request")
			return
		}
		if !c.can.manage {
			c.badRequest(ctx, "this device may not review what an agent asks for")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		acc, err := ws.AgentAccess(m.Name)
		if err != nil {
			c.failed(ctx, "agent.request", err)
			return
		}
		c.send(ctx, AgentRequestInfo{Type: "agent.request", Ws: m.Ws, Request: view.AgentRequestOf(acc)})
	case "agent.accept":
		c.agentAccept(ctx, data)
	default:
		c.badRequest(ctx, "unknown action: "+cmd)
	}
}

// agentAccept accepts an agent's request and tells every device: the request is household state, and
// so are the roster's pending tools and the tree.
func (c *conn) agentAccept(ctx context.Context, data []byte) {
	var m AgentAcceptCmd
	if err := json.Unmarshal(data, &m); err != nil {
		c.badRequest(ctx, "bad agent.accept")
		return
	}
	if !c.can.manage {
		c.badRequest(ctx, "this device may not accept what an agent asks for")
		return
	}
	cells := make(map[string]permtree.Cell, len(m.Cells))
	for tool, name := range m.Cells {
		cell, ok := view.CellOf(name)
		if !ok {
			c.badRequest(ctx, "agent.accept: cell of "+tool+" must be allow, ask or off")
			return
		}
		cells[tool] = cell
	}
	ws, ok := c.workspace(ctx, m.Ws)
	if !ok {
		return
	}
	rules, err := ws.AcceptAgent(m.Name, cells)
	if err != nil {
		c.badRequest(ctx, "agent.accept: "+err.Error())
		return
	}
	c.log.Info("accepted an agent's request", "ws", m.Ws, "agent", m.Name, "rules", len(rules))
	acc, err := ws.AgentAccess(m.Name)
	if err != nil {
		c.failed(ctx, "agent.accept", err)
		return
	}
	c.hub.broadcast(AgentRequestInfo{Type: "agent.request", Ws: m.Ws, Request: view.AgentRequestOf(acc)})
	c.hub.broadcast(AgentList{Type: "agent.list", Ws: m.Ws, Agents: view.Agents(ws, time.Now())})
	c.hub.broadcast(PermissionChanged{Type: "permission.changed", Ws: m.Ws})
}
