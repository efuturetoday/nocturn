package serve

import (
	"context"
	"encoding/json"

	"github.com/efuturetoday/nocturn/internal/mcp"
	"github.com/efuturetoday/nocturn/internal/view"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// MCPListCmd requests a workspace's MCP servers and how each one fared (client → server).
type MCPListCmd struct {
	Cmd string `json:"cmd" tstype:"'mcp.list'"`
	Ws  string `json:"ws"`
}

// MCPAddCmd declares a server (client → server). No credential's value rides along: Secret names a
// secret of the permission tree by its alias (secret.list), which the server connects with once its
// own column allows it, and declaring it sets that Allow; a new one is made with secret.create first.
// OAuth runs through the auth.* domain this app already speaks. Secret excludes Auth and OAuth.
type MCPAddCmd struct {
	Cmd    string    `json:"cmd" tstype:"'mcp.add'"`
	Ws     string    `json:"ws"`
	Name   string    `json:"name"`
	URL    string    `json:"url"`
	Auth   string    `json:"auth,omitempty"`
	OAuth  *MCPOAuth `json:"oauth,omitempty"`
	Secret string    `json:"secret,omitempty"`
}

// MCPOAuth is an OAuth client a server is declared with: its endpoints, the client it registers as,
// and the scopes to ask for. Named as mcp.json names them, because that is the file it becomes.
type MCPOAuth struct {
	AuthURL      string   `json:"auth_url"`
	TokenURL     string   `json:"token_url"`
	ClientID     string   `json:"client_id"`
	ClientSecret string   `json:"client_secret"`
	Scopes       []string `json:"scopes"`
}

// server is the declaration an mcp.add asks for.
func (m MCPAddCmd) server() mcp.Server {
	srv := mcp.Server{Name: m.Name, URL: m.URL, Auth: m.Auth, Secret: m.Secret}
	if o := m.OAuth; o != nil {
		srv.OAuth = &mcp.OAuthDecl{
			AuthURL: o.AuthURL, TokenURL: o.TokenURL,
			ClientID: o.ClientID, ClientSecret: o.ClientSecret, Scopes: o.Scopes,
		}
	}
	return srv
}

// MCPRemoveCmd drops a server's folder — its declaration and its secret shard (client → server).
type MCPRemoveCmd struct {
	Cmd  string `json:"cmd" tstype:"'mcp.remove'"`
	Ws   string `json:"ws"`
	Name string `json:"name"`
}

// MCPList carries a workspace's servers (server → client).
type MCPList struct {
	Type  string           `json:"type" tstype:"'mcp.list'"`
	Ws    string           `json:"ws"`
	Items []view.MCPServer `json:"items"`
}

// mcpCmd dispatches an mcp.* action.
//
// Listing is ungated: which servers a workspace declares, and which of them failed, is the same kind
// of fact as which workspaces exist. Declaring or dropping one takes `manage`.
//
// Trying a server AGAIN is not here, and that is the point of where it went. Re-running discovery
// re-runs all of it — agents, skills, plugins, servers — so a command named for one of them would
// promise a part and do the whole. It is workspace.reload.
func (c *conn) mcpCmd(ctx context.Context, cmd string, data []byte) {
	switch cmd {
	case "mcp.list":
		var m MCPListCmd
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad mcp.list")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		c.send(ctx, mcpList(ws))
		return
	}

	if !c.can.manage {
		c.badRequest(ctx, "this device may not manage the household's MCP servers")
		return
	}

	switch cmd {
	case "mcp.add":
		var m MCPAddCmd
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad mcp.add") // never the decoder's text: it may quote a client secret
			return
		}
		if m.OAuth != nil && m.OAuth.ClientSecret != "" && !c.private {
			c.log.Warn("mcp add refused: an OAuth client secret over a connection that is not private", "server", m.Name)
			c.badRequest(ctx, "mcp.add: "+notPrivateValue)
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		srv := m.server()
		if err := ws.Extensions().AddMCPServer(srv); err != nil {
			c.badRequest(ctx, err.Error())
			return
		}
		// The declaration is on disk and the handshake has not run, so the server is CONNECTING and
		// the list says so. Reporting "failed" for a server nobody has tried yet would be a lie, and
		// reporting nothing would leave a device staring at a list its own command is missing from.
		first := mcpList(ws)
		first.Items = append(first.Items, view.MCPServer{
			Name: srv.Name, URL: srv.URL, State: view.MCPStateConnecting,
			Auth: view.MCPAuth(workspace.MCPAuthOf(srv)), Secret: srv.Secret,
		})
		c.applyMCP(ws, "add", m.Name, first)

	case "mcp.remove":
		var m MCPRemoveCmd
		if err := json.Unmarshal(data, &m); err != nil || m.Name == "" {
			c.badRequest(ctx, "bad mcp.remove")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		// The declaration goes, and the remembered network grant of its host with it
		// (Extensions.RemoveMCPServer).
		if err := ws.Extensions().RemoveMCPServer(m.Name); err != nil {
			c.badRequest(ctx, err.Error())
			return
		}
		c.applyMCP(ws, "remove", m.Name, mcpListWithout(ws, m.Name))

	default:
		c.badRequest(ctx, "unknown action: "+cmd)
	}
}

// applyMCP broadcasts the set as the caller says it now stands, then reloads the workspace and
// broadcasts what actually happened.
//
// Twice on purpose. A reload runs every server's handshake, each bounded at thirty seconds, and it
// runs on this connection's read loop — awaiting it would leave the device unable to send so much as
// a chat message meanwhile. So the first list goes out immediately, carrying `connecting` for a
// server that has not been tried, and the second carries what actually happened.
func (c *conn) applyMCP(ws extensions, action, name string, first MCPList) {
	c.hub.broadcast(first)

	log := c.log.With("ws", ws.Name(), "server", name, "action", action)
	log.Info("mcp servers changed")
	go func() {
		if err := ws.Reload(); err != nil {
			log.Error("reloading the workspace after an MCP change", "err", err)
			return
		}
		c.hub.broadcast(mcpList(ws))
	}()
}

// mcpListWithout is the list as it will be once the reload catches up with a removal.
//
// The inventory still holds the removed server until then — it describes the snapshot in use, not the
// disk — so sending it unchanged would say "connected" about a folder that is already gone. It comes
// back a second later corrected, which is exactly the flicker a person reads as the app not having
// understood them.
func mcpListWithout(ws contents, name string) MCPList {
	out := mcpList(ws)
	kept := out.Items[:0]
	for _, it := range out.Items {
		if it.Name != name {
			kept = append(kept, it)
		}
	}
	out.Items = kept
	return out
}

// mcpList renders a workspace's servers for the wire.
func mcpList(ws contents) MCPList {
	return MCPList{Type: "mcp.list", Ws: ws.Name(), Items: view.MCPServers(ws)}
}
