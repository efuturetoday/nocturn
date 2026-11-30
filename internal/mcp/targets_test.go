package mcp_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/mcp"
	"github.com/efuturetoday/nocturn/internal/permtree"
)

// A server declaration's mapping must be one that can be applied.
func TestServer_Validate_Targets(t *testing.T) {
	srv := mcp.Server{Name: "mail", URL: "https://mail.example/mcp", Targets: map[string]extension.Target{
		"send": {Type: permtree.Address, Args: []string{"/to"}},
	}}
	if err := srv.Validate(); err != nil {
		t.Fatalf("a valid mapping rejected: %v", err)
	}
	srv.Targets["send"] = extension.Target{Type: permtree.Address, Args: []string{"to"}}
	if err := srv.Validate(); err == nil {
		t.Fatal("a mapping whose arg is not a JSON pointer was accepted")
	}
}

// Tools reports what the tree needs of each tool: the server's own name, its readOnlyHint, the mapping
// in force (the owner's over the publisher's) or, without one, a proposal. A mapped call whose
// targets cannot be read never reaches the server.
func TestConn_ToolsCarryMappingHintAndProposal(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     *int64 `json:"id"`
			Method string `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.ID == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		resp := map[string]any{"jsonrpc": "2.0", "id": *req.ID}
		str := map[string]any{"type": "string"}
		switch req.Method {
		case "initialize":
			resp["result"] = map[string]any{"protocolVersion": "2025-11-25"}
		case "tools/list":
			resp["result"] = map[string]any{"tools": []map[string]any{
				{"name": "send", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"to": str, "cc": str}}},
				{"name": "fetch", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"url": str}}, "annotations": map[string]any{"readOnlyHint": true}},
			}}
		case "tools/call":
			calls++
			resp["result"] = map[string]any{"content": []map[string]any{{"type": "text", "text": "ok"}}}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	owner := extension.Target{Type: permtree.Address, Args: []string{"/to"}}
	conn, err := mcp.NewConn(mcp.Server{Name: "mail", URL: srv.URL, Targets: map[string]extension.Target{"send": owner}}, nil, testScanner())
	if err != nil {
		t.Fatal(err)
	}
	conn.SetPublishedTargets(map[string]extension.Target{"send": {Type: permtree.Address, Args: []string{"/to", "/cc"}}})
	if err := conn.Connect(context.Background()); err != nil {
		t.Fatal(err)
	}
	tools, err := conn.Tools(context.Background())
	if err != nil || len(tools) != 2 {
		t.Fatalf("Tools = %v, %v", tools, err)
	}
	send, fetch := tools[0], tools[1]
	if send.Remote != "send" || send.ReadOnly || len(send.Target.Args) != 1 || send.Proposed.Mapped() {
		t.Fatalf("send = %+v, want the owner's mapping and no proposal", send)
	}
	if fetch.Remote != "fetch" || !fetch.ReadOnly || fetch.Target.Mapped() || fetch.Proposed.Type != permtree.Host {
		t.Fatalf("fetch = %+v, want read-only, unmapped, a host proposed", fetch)
	}
	if _, err := send.Call(allowAll(), `{"cc": "a@b.example"}`); !errors.Is(err, extension.ErrNoTarget) {
		t.Fatalf("a send without its target: err = %v, want ErrNoTarget", err)
	}
	if _, err := send.Call(allowAll(), `{"to": "a@b.example"}`); err != nil {
		t.Fatalf("a send with its target, ungated: %v", err)
	}
	if calls != 1 {
		t.Fatalf("%d calls reached the server, want 1", calls)
	}
}
