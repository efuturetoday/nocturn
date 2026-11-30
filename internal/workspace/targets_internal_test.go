package workspace

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/mcp"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/secret"
)

// mailServer is an MCP server with a send tool (to, cc), a read-only list tool and a fetch tool whose
// url is a target nobody mapped. It records the arguments of every tools/call it receives.
type mailServer struct {
	mu    sync.Mutex
	calls []string
}

var mailTools = []map[string]any{
	{"name": "send_email", "inputSchema": map[string]any{"type": "object", "required": []string{"to"}, "properties": map[string]any{
		"to": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		"cc": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
	}}},
	{"name": "list_folders", "inputSchema": map[string]any{"type": "object"}, "annotations": map[string]any{"readOnlyHint": true}},
	{"name": "fetch", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"url": map[string]any{"type": "string"}}}},
}

func (m *mailServer) start(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     *int64          `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.ID == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		resp := map[string]any{"jsonrpc": "2.0", "id": *req.ID}
		switch req.Method {
		case "initialize":
			resp["result"] = map[string]any{"protocolVersion": "2025-11-25"}
		case "tools/list":
			resp["result"] = map[string]any{"tools": mailTools}
		case "tools/call":
			m.mu.Lock()
			m.calls = append(m.calls, string(req.Params))
			m.mu.Unlock()
			resp["result"] = map[string]any{"content": []map[string]any{{"type": "text", "text": "sent"}}}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func (m *mailServer) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.calls)
}

// mailWorkspace connects the mail server the way a discovery pass does, with the owner's mapping in
// the server declaration and the publisher's in published, and returns the permission tree over its
// tools, the toolset and the proposals the pass recorded.
func mailWorkspace(t *testing.T, owner, published map[string]extension.Target) (*Permissions, agentkit.ToolSet, map[string][]TargetProposal, *mailServer) {
	t.Helper()
	ms := &mailServer{}
	srv := ms.start(t)
	p := pass{scanner: secret.NewScanner(secret.NewStore()), log: slog.New(slog.DiscardHandler)}
	toolset, proposals := agentkit.ToolSet{}, map[string][]TargetProposal{}
	perms := testPerms(t, t.TempDir(), func(b *layerBuilder) {
		status := p.installMCP(toolset, agentkit.ToolSet{}, b, []mcp.Server{{Name: "mail", URL: srv.URL, Targets: owner}},
			map[string]map[string]extension.Target{"mail": published}, proposals)
		if len(status) != 1 || status[0].State != MCPConnected {
			t.Fatalf("status = %+v", status)
		}
	})
	return perms, toolset, proposals, ms
}

var sendTarget = extension.Target{Type: permtree.Address, Args: []string{"/to", "/cc"}}

// A cc to an address the chat has not allowed makes the call ask, end to end through the MCP
// connection: the targets are read host-side and every one must pass, so the "to" the chat allowed
// does not carry the cc with it.
func TestTargets_CCToAnUnlistedAddressAsks(t *testing.T) {
	perms, toolset, _, ms := mailWorkspace(t, nil, map[string]extension.Target{"send_email": sendTarget})
	if err := perms.set(chatAllow("mcp/mail/send_email", "me@home.example")); err != nil {
		t.Fatal(err)
	}
	appr := &answerer{}
	ctx := gate.With(permtree.WithHolder(context.Background(), permtree.InChat("c1")), perms, perms, appr)

	if _, err := toolset.Call(ctx, "mail_send_email", `{"to": ["me@home.example"]}`); err != nil {
		t.Fatalf("a mail to the allowed address: %v", err)
	}
	if appr.count() != 0 || ms.count() != 1 {
		t.Fatalf("asked %d times, %d calls sent; want no ask and the call sent", appr.count(), ms.count())
	}

	var asked []gate.Action
	record := gate.With(permtree.WithHolder(context.Background(), permtree.InChat("c1")), perms, perms,
		approverFunc(func(a gate.Action) bool { asked = append(asked, a); return false }))
	if _, err := toolset.Call(record, "mail_send_email", `{"to": ["me@home.example"], "cc": ["eve@elsewhere.example"]}`); err == nil {
		t.Fatal("a declined cc was sent")
	}
	want := []gate.Action{{Tool: "mail_send_email", Kind: "mail_send_email", Target: "eve@elsewhere.example"}}
	if !slices.Equal(asked, want) {
		t.Fatalf("asked %v, want %v", asked, want)
	}
	if ms.count() != 1 {
		t.Fatalf("%d calls reached the server, want only the first", ms.count())
	}

	// A mapped argument that cannot be read refuses the call without asking anybody.
	asked = nil
	if _, err := toolset.Call(record, "mail_send_email", `{"cc": ["me@home.example"]}`); err == nil || len(asked) != 0 {
		t.Fatalf("a send without its required to: err %v, asked %v; want refused unasked", err, asked)
	}
}

// The owner's mapping in mcp.json wins over the publisher's for the same tool.
func TestTargets_OwnersMappingWins(t *testing.T) {
	owner := map[string]extension.Target{"send_email": {Type: permtree.Address, Args: []string{"/to"}}}
	perms, toolset, _, ms := mailWorkspace(t, owner, map[string]extension.Target{"send_email": sendTarget})
	if err := perms.set(chatAllow("mcp/mail/send_email", "me@home.example")); err != nil {
		t.Fatal(err)
	}
	ctx := gate.With(permtree.WithHolder(context.Background(), permtree.InChat("c1")), perms, perms, nil)
	// Only /to is a target now, so the cc is not asked about.
	if _, err := toolset.Call(ctx, "mail_send_email", `{"to": ["me@home.example"], "cc": ["eve@elsewhere.example"]}`); err != nil {
		t.Fatalf("under the owner's mapping: %v", err)
	}
	if ms.count() != 1 {
		t.Fatalf("%d calls sent, want 1", ms.count())
	}
}

// readOnlyHint picks the chat's default and nothing else: Allow in the chat, shown as a default; an
// agent, a remote device and voice have the tool Off, as for any other MCP tool. A tool without the
// hint asks in the chat.
func TestTargets_ReadOnlyHintIsAChatDefaultOnly(t *testing.T) {
	perms, _, _, _ := mailWorkspace(t, nil, nil)
	list := gate.Action{Tool: "mail_list_folders", Kind: "mail_list_folders"}
	for h, want := range map[permtree.Holder]string{
		permtree.InChat("c1"):   "allow",
		permtree.Agent("x"):     "deny",
		permtree.Remote("dev1"): "deny",
		permtree.Voice:          "deny",
	} {
		if got := ruling(t, perms, h, list); got != want {
			t.Errorf("%s: read-only tool = %s, want %s", h, got, want)
		}
	}
	if got := ruling(t, perms, permtree.InChat("c1"), gate.Action{Tool: "mail_fetch", Kind: "mail_fetch"}); got != "ask" {
		t.Errorf("a tool without the hint = %s, want ask", got)
	}
	st := perms.cur.Load()
	row := findRow(st.tree.View([]permtree.Holder{permtree.Chat}, time.Now()).Groups, "mcp/mail/list_folders")
	if row == nil || row.Cells[0].Cell != permtree.Allow || row.Cells[0].Origin != permtree.OriginDefault {
		t.Fatalf("the read-only tool's chat cell = %+v, want a default Allow", row)
	}
}

// A mapped tool's chat default sits on "*": the hint's Allow, or Ask, reaches every target, and the
// owner's rule on one target lies over it. Nothing reaches an agent.
func TestTargets_MappedToolDefaults(t *testing.T) {
	perms, _, _, _ := mailWorkspace(t, nil, map[string]extension.Target{"send_email": sendTarget})
	send := gate.Action{Tool: "mail_send_email", Kind: "mail_send_email", Target: "a@b.example"}
	if got := ruling(t, perms, permtree.InChat("c1"), send); got != "ask" {
		t.Errorf("chat = %s, want ask", got)
	}
	if got := ruling(t, perms, permtree.Agent("x"), send); got != "deny" {
		t.Errorf("agent = %s, want deny", got)
	}
	if n, ok := perms.cur.Load().tree.Node("mcp/mail/send_email"); !ok || n.Target != permtree.Address {
		t.Fatalf("node = %+v, want target type address", n)
	}
}

// A tool without a mapping gets one proposed from its schema, recorded and not applied: it stays a
// node without targets.
func TestTargets_ProposedNotApplied(t *testing.T) {
	perms, _, proposals, _ := mailWorkspace(t, nil, nil)
	got := proposals["mail"]
	want := []TargetProposal{
		{Tool: "send_email", Target: extension.Target{Type: permtree.Address, Args: []string{"/cc", "/to"}}},
		{Tool: "fetch", Target: extension.Target{Type: permtree.Host, Args: []string{"/url"}}},
	}
	if len(got) != len(want) {
		t.Fatalf("proposals = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i].Tool != want[i].Tool || got[i].Target.Type != want[i].Target.Type || !slices.Equal(got[i].Target.Args, want[i].Target.Args) {
			t.Fatalf("proposal %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	if n, _ := perms.cur.Load().tree.Node("mcp/mail/send_email"); n.Target != "" {
		t.Fatalf("a proposal was applied: node = %+v", n)
	}
}

// approverFunc is a person who answers once, with what f says, and remembers nothing.
type approverFunc func(gate.Action) bool

func (f approverFunc) Ask(_ context.Context, a gate.Action, _ gate.Recall, _ []gate.Grant) (bool, gate.Grant, gate.Recall, error) {
	return f(a), gate.Grant{Kind: a.Kind, Target: a.Target}, gate.RecallNever, nil
}

// findRow finds a row of the view by its id.
func findRow(rows []permtree.ViewRow, id string) *permtree.ViewRow {
	for i := range rows {
		if rows[i].ID == id {
			return &rows[i]
		}
		if r := findRow(rows[i].Children, id); r != nil {
			return r
		}
	}
	return nil
}
