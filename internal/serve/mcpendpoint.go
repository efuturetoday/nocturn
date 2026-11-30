package serve

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/auth"
	"github.com/efuturetoday/nocturn/internal/mcpserver"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// remoteInstructions tells the client's model how this server's tools behave, in the initialize
// result. The one thing it must know is that a person decides, and that deciding takes time.
const remoteInstructions = "Tools of a nocturn household. A call may wait until a person approves it on their phone, " +
	"so it can take minutes; " +
	"a refusal comes back as the tool's error. Do not retry a refused call."

// handleMCP serves a workspace's exposed tools to a remote agent over MCP: /mcp is the default
// workspace, /mcp/{ws} another. The bearer must belong to a device that may call tools (an agent, or
// a household device); the device's column of the workspace's permission tree must offer tools. Every
// call is decided in that column, and an ask there is asked of a person (workspace.CallRemote).
func handleMCP(w http.ResponseWriter, r *http.Request, spaces *workspace.Registry, devices *auth.Store, version string, log *slog.Logger) {
	dev, ok := devices.Lookup(bearerOf(r))
	if !ok {
		w.Header().Set("WWW-Authenticate", `Bearer realm="nocturn"`)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if !capabilitiesOf(dev.Class).tools {
		log.Warn("mcp refused", "remote", r.RemoteAddr, "device", dev.ID, "class", dev.Class)
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	name := r.PathValue("ws")
	if name == "" {
		name = workspace.DefaultWorkspace
	}
	ws, ok := lookup(spaces, name)
	if !ok {
		http.Error(w, "no such workspace", http.StatusNotFound)
		return
	}
	specs, ok := ws.RemoteTools(dev.ID)
	if !ok {
		http.Error(w, workspace.ErrNotExposed.Error(), http.StatusNotFound)
		return
	}
	devices.UpdateLastUsed(bearerOf(r))
	mcpserver.Serve(w, r, remoteBackend{ws: ws, specs: specs, device: dev.ID, name: dev.Name, log: log}, mcpserver.Info{
		Name: "nocturn", Version: version, Instructions: remoteInstructions,
	})
}

// remoteBackend is a workspace as an MCP backend for one request.
type remoteBackend struct {
	ws     exposedTools
	specs  []agentkit.ToolSpec
	device string // the device's id: its column of the permission tree
	name   string // what it is called, for the log
	log    *slog.Logger
}

var _ mcpserver.Backend = remoteBackend{}

func (b remoteBackend) Tools() []agentkit.ToolSpec { return b.specs }

func (b remoteBackend) Call(ctx context.Context, name, args string) (string, error) {
	b.log.Info("remote tool call", "ws", b.ws.Name(), "device", b.name, "tool", name)
	return b.ws.CallRemote(ctx, b.device, name, args)
}
