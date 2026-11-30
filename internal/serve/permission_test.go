package serve

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/auth"
	"github.com/efuturetoday/nocturn/internal/netgate"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/view"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// owner is a connection of the companion app over a real, empty workspace "main": it may manage, and
// it is attached to the hub so a broadcast reaches it as it reaches every device.
func owner(t *testing.T) *conn {
	t.Helper()
	devices, err := auth.New(t.TempDir() + "/devices.json")
	if err != nil {
		t.Fatal(err)
	}
	// As the daemon composes it: the workspace knows the paired agent devices from the registry.
	c := connWith(openRegistry(t, workspace.Host{LLM: fakeLLM{}, Log: slog.New(slog.DiscardHandler), RemoteDevices: RemoteAgents(devices)}))
	c.devices = devices
	c.can = capabilitiesOf(auth.ClassApp)
	c.hub.add(c)
	return c
}

// send runs a command through the dispatcher, as a socket would.
func (c *conn) run(t *testing.T, cmd map[string]any) {
	t.Helper()
	data, err := json.Marshal(cmd)
	if err != nil {
		t.Fatal(err)
	}
	c.dispatch(context.Background(), data)
}

func findNode(nodes []view.PermissionNode, id string) *view.PermissionNode {
	for i := range nodes {
		if nodes[i].ID == id && nodes[i].Kind != "target" {
			return &nodes[i]
		}
		if n := findNode(nodes[i].Children, id); n != nil {
			return n
		}
	}
	return nil
}

func cellOf(n *view.PermissionNode, holder string) view.PermissionCell {
	for _, c := range n.Cells {
		if c.Holder == holder {
			return c
		}
	}
	return view.PermissionCell{}
}

// permission.tree is the tree the terminal shows: every holder a column, every tool a row with the cell
// that decides there and where it comes from, the defaults included.
func TestPermissionTree_ListsTheTreeWithOriginsAndLocks(t *testing.T) {
	c := owner(t)
	c.run(t, map[string]any{"cmd": "permission.tree", "ws": "main"})
	got, ok := recv(t, c).(PermissionTreeReply)
	if !ok || got.Type != "permission.tree" || got.Ws != "main" {
		t.Fatalf("reply = %+v", got)
	}
	for _, h := range []view.PermissionHolder{{ID: "chat", Kind: view.HolderKindChat}, {ID: "voice", Kind: view.HolderKindVoice}} {
		if !slices.Contains(got.Tree.Holders, h) {
			t.Errorf("holders = %v, want %+v", got.Tree.Holders, h)
		}
	}
	read := findNode(got.Tree.Nodes, "builtin/http_read")
	if read == nil || read.Kind != "tool" || read.Type != "host" || len(read.Cells) != len(got.Tree.Holders) {
		t.Fatalf("http_read = %+v", read)
	}
	// A tool with targets has its default on the explicit "*", as a row of its own.
	var star *view.PermissionNode
	for i := range read.Children {
		if read.Children[i].Pattern == "*" {
			star = &read.Children[i]
		}
	}
	if star == nil {
		t.Fatalf("http_read has no row for *: %+v", read.Children)
	}
	if cc := cellOf(star, "chat"); cc.Origin != "default" || cc.Where != "default" || cc.Cell == "off" {
		t.Errorf("the chat's default at * shows as %+v", cc)
	}
	// What an agent has by default is nothing.
	if f := cellOf(findNode(got.Tree.Nodes, "builtin/file_write"), "voice"); f.Cell != "off" || f.Origin != "none" {
		t.Errorf("voice at file_write = %+v, want off with nothing behind it", f)
	}
}

// A paired agent device has a column before the owner has set anything for it.
func TestPermissionTree_ShowsPairedAgentDevices(t *testing.T) {
	c := owner(t)
	if _, err := c.devices.Mint("claude", auth.ClassAgent); err != nil {
		t.Fatal(err)
	}
	dev := c.devices.List()[0]
	c.run(t, map[string]any{"cmd": "permission.tree", "ws": "main"})
	got := recv(t, c).(PermissionTreeReply)
	if want := (view.PermissionHolder{ID: "remote:" + dev.ID, Kind: view.HolderKindRemote}); !slices.Contains(got.Tree.Holders, want) {
		t.Errorf("holders = %v, want the agent device's column %+v", got.Tree.Holders, want)
	}
}

// permission.set stores the owner's rule and decides at once; the reply says what was stored and the
// broadcast makes every device read the tree again.
func TestPermissionSet_StoresTheOwnersRuleAndBroadcasts(t *testing.T) {
	c := owner(t)
	c.run(t, map[string]any{
		"cmd": "permission.set", "ws": "main", "holder": "agent:scribe", "node": "builtin/file_write",
		"target": "notes/*", "cell": "allow",
	})
	saved, ok := recv(t, c).(PermissionSaved)
	if !ok || saved.Rule.Holder != "agent:scribe" || saved.Rule.Target != "notes/*" || saved.Rule.Cell != "allow" ||
		saved.Rule.Source != "owner" || saved.Warn != "" {
		t.Fatalf("saved = %+v", saved)
	}
	if ch, ok := recv(t, c).(PermissionChanged); !ok || ch.Ws != "main" {
		t.Fatalf("broadcast = %+v", ch)
	}

	c.run(t, map[string]any{"cmd": "permission.tree", "ws": "main"})
	tree := recv(t, c).(PermissionTreeReply).Tree
	n := findNode(tree.Nodes, "builtin/file_write")
	var pattern *view.PermissionNode
	for i := range n.Children {
		if n.Children[i].Kind == "target" && n.Children[i].Pattern == "notes/*" {
			pattern = &n.Children[i]
		}
	}
	if pattern == nil {
		t.Fatalf("file_write has no row for notes/*: %+v", n.Children)
	}
	if cc := cellOf(pattern, "agent:scribe"); cc.Cell != "allow" || cc.Origin != "set" || cc.Source != "owner" || cc.Where != "set by owner" {
		t.Errorf("agent cell = %+v", cc)
	}
}

// Allow on a tool that takes targets covers none of them, and the reply says so.
func TestPermissionSet_AllowOnATargetedToolWarns(t *testing.T) {
	c := owner(t)
	c.run(t, map[string]any{"cmd": "permission.set", "ws": "main", "holder": "chat", "node": "builtin/file_write", "cell": "allow"})
	saved := recv(t, c).(PermissionSaved)
	if !strings.Contains(saved.Warn, `"*"`) {
		t.Errorf("warn = %q, want the hint about \"*\"", saved.Warn)
	}
}

// A lock is kept with an ask or an off, and shows on the node and its patterns.
func TestPermissionSet_LockShowsOnTheTree(t *testing.T) {
	c := owner(t)
	c.run(t, map[string]any{"cmd": "permission.set", "ws": "main", "holder": "chat", "node": "builtin/http_write", "cell": "ask", "lock": true})
	if s := recv(t, c).(PermissionSaved); !s.Rule.Locked {
		t.Fatalf("saved = %+v", s)
	}
	recv(t, c) // changed
	c.run(t, map[string]any{"cmd": "permission.tree", "ws": "main"})
	n := findNode(recv(t, c).(PermissionTreeReply).Tree.Nodes, "builtin/http_write")
	if !n.Locked || !contains(cellOf(n, "chat").Where, "locked") {
		t.Errorf("node = %+v, want it locked", n)
	}
}

// What the CLI refuses the app refuses, with the same words, and nothing is stored.
func TestPermissionSet_RefusesWhatTheTerminalRefuses(t *testing.T) {
	for _, tt := range []struct {
		name string
		cmd  map[string]any
		want string
	}{
		{"a chat's own column", map[string]any{"holder": "chat:abc", "node": "builtin/file_write", "target": "a", "cell": "allow"}, "its answers set"},
		{"a lock that allows", map[string]any{"holder": "chat", "node": "builtin/time_now", "cell": "allow", "lock": true}, "lock"},
		{"no such node", map[string]any{"holder": "chat", "node": "builtin/nope", "cell": "ask"}, "no node"},
		{"a target where there are none", map[string]any{"holder": "chat", "node": "builtin/time_now", "target": "x", "cell": "ask"}, "no targets"},
		{"an unknown holder", map[string]any{"holder": "somebody", "node": "builtin/time_now", "cell": "ask"}, "unknown holder"},
		{"an unknown cell", map[string]any{"holder": "chat", "node": "builtin/time_now", "cell": "maybe"}, "allow, ask or off"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := owner(t)
			tt.cmd["cmd"], tt.cmd["ws"] = "permission.set", "main"
			c.run(t, tt.cmd)
			recvError(t, c, tt.want)
			select {
			case m := <-c.control:
				t.Errorf("a refused edit still sent %T", m)
			default:
			}
		})
	}
}

// permission.clear drops one holder's rule at a place, which is how a pattern leaves a column; one that
// was not there is not an error.
func TestPermissionClear(t *testing.T) {
	c := owner(t)
	c.run(t, map[string]any{"cmd": "permission.set", "ws": "main", "holder": "voice", "node": "builtin/file_write", "target": "a/*", "cell": "allow"})
	recv(t, c)
	recv(t, c)
	for range 2 { // the second finds nothing to drop
		c.run(t, map[string]any{"cmd": "permission.clear", "ws": "main", "holder": "voice", "node": "builtin/file_write", "target": "a/*"})
		if _, ok := recv(t, c).(PermissionChanged); !ok {
			t.Fatal("clear did not broadcast the change")
		}
	}
	c.run(t, map[string]any{"cmd": "permission.tree", "ws": "main"})
	n := findNode(recv(t, c).(PermissionTreeReply).Tree.Nodes, "builtin/file_write")
	for _, ch := range n.Children {
		if ch.Pattern == "a/*" {
			t.Errorf("the pattern row is still there: %+v", ch)
		}
	}
}

// permission.end ends the timed grant one chat holds, and only that chat's.
func TestPermissionEnd_EndsOneChatsTimedGrant(t *testing.T) {
	c := owner(t)
	ws, _ := c.workspace(context.Background(), "main")
	perms := ws.Permissions()
	if err := rememberTimed(t, perms, "c1"); err != nil {
		t.Fatal(err)
	}
	c.run(t, map[string]any{"cmd": "permission.tree", "ws": "main"})
	n := findNode(recv(t, c).(PermissionTreeReply).Tree.Nodes, "builtin/http_read")
	var ticks []view.PermissionTick
	for _, ch := range n.Children {
		if ch.Pattern == "api.example.com" {
			ticks = cellOf(&ch, "chat").Ticks
		}
	}
	if len(ticks) != 1 || ticks[0].Chat != "c1" {
		t.Fatalf("ticks = %+v, want c1's timed grant", ticks)
	}

	c.run(t, map[string]any{"cmd": "permission.end", "ws": "main", "chat": "c1", "node": "builtin/http_read", "target": "api.example.com"})
	if _, ok := recv(t, c).(PermissionChanged); !ok {
		t.Fatal("end did not broadcast")
	}
	if got := len(ws.Permissions().ChatRules()); got != 0 {
		t.Errorf("%d chat rules left after ending the grant", got)
	}
}

// Everything under permission.* is the owner's: a device without manage can neither read nor change.
func TestPermission_RefusedWithoutManage(t *testing.T) {
	for _, cmd := range []string{"permission.tree", "permission.set", "permission.clear", "permission.end"} {
		t.Run(cmd, func(t *testing.T) {
			c := owner(t)
			c.can = capabilitiesOf(auth.ClassAppliance)
			c.run(t, map[string]any{"cmd": cmd, "ws": "main", "holder": "chat", "node": "builtin/time_now", "cell": "ask", "chat": "c1"})
			recvError(t, c, "may not")
		})
	}
}

func TestPermission_BadJSONAndUnknownAction(t *testing.T) {
	for _, cmd := range []string{"permission.tree", "permission.set", "permission.clear", "permission.end"} {
		c := owner(t)
		c.permissionCmd(context.Background(), cmd, []byte(`{nope`))
		recvError(t, c, "bad "+cmd)
	}
	c := owner(t)
	c.permissionCmd(context.Background(), "permission.bogus", []byte(`{}`))
	recvError(t, c, "unknown action")
}

// rememberTimed is the answer "for a while" to an ask of http_read about api.example.com in chat id.
func rememberTimed(t *testing.T, perms *workspace.Permissions, id string) error {
	t.Helper()
	ctx := permtree.WithHolder(context.Background(), permtree.InChat(id))
	a := gate.Action{Tool: "http_read", Kind: netgate.Kind, Target: "api.example.com"}
	return perms.Remember(ctx, a, gate.Grant{Kind: netgate.Kind, Target: "api.example.com"}, gate.RecallSession)
}
