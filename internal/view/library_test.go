package view_test

import (
	"testing"

	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/library"
	"github.com/efuturetoday/nocturn/internal/view"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// The install review shows the cell a chat will hold at what an entry brings, from the default layer
// itself: a plugin's tools are the chat's (Allow), a server's ask, and one the server marks
// read-only is allowed.
func TestEntry_SaysTheChatsDefault(t *testing.T) {
	plugin := view.Entry(library.Item{ID: "meter", PluginScript: "x",
		PluginManifest: `{"name":"meter","version":"1","tools":[{"name":"read","description":"Read it"}]}`})
	if len(plugin.ToolInfo) != 1 || plugin.ToolInfo[0].Chat != view.CellAllow || plugin.ServerChat != "" {
		t.Fatalf("a plugin's tools show %+v, server %q; want allow and no server", plugin.ToolInfo, plugin.ServerChat)
	}

	server := view.Entry(library.Item{ID: "deepwiki", MCP: `{"url":"https://mcp.deepwiki.com/mcp"}`})
	if server.ServerChat != view.CellAsk || len(server.ToolInfo) != 0 {
		t.Fatalf("a server shows %q, tools %+v; want ask and none listed", server.ServerChat, server.ToolInfo)
	}

	if workspace.ChatDefault(extension.PayloadMCP, true).String() != string(view.CellAllow) {
		t.Fatal("a read-only server tool is not the chat's")
	}
}
