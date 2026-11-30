package mcpserver_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/mcp"
	"github.com/efuturetoday/nocturn/internal/mcpserver"
)

// backend offers echo (returns its arguments) and fail (always fails), and records calls.
type backend struct{ calls []string }

func (b *backend) Tools() []agentkit.ToolSpec {
	return []agentkit.ToolSpec{
		{Name: "echo", Description: "echo", Parameters: agentkit.Object(agentkit.Prop("text", agentkit.String("what to echo"))).Require("text")},
		{Name: "fail", Description: "fails"},
	}
}

func (b *backend) Call(_ context.Context, name, args string) (string, error) {
	b.calls = append(b.calls, name+" "+args)
	if name == "fail" {
		return "", errors.New("gate: denied")
	}
	return args, nil
}

var info = mcpserver.Info{Name: "nocturn", Version: "test", Instructions: "tools of a household"}

func server(t *testing.T, b mcpserver.Backend) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { mcpserver.Serve(w, r, b, info) }))
	t.Cleanup(srv.Close)
	return srv
}

// rpc posts one message and decodes the reply (nil for an empty body).
func rpc(t *testing.T, url string, msg any, header map[string]string) (int, map[string]any) {
	t.Helper()
	raw, _ := json.Marshal(msg)
	req, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if len(bytes.TrimSpace(body)) == 0 || res.Header.Get("Content-Type") != "application/json" {
		return res.StatusCode, nil
	}
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("reply %q: %v", body, err)
	}
	return res.StatusCode, out
}

func errCode(m map[string]any) int {
	e, _ := m["error"].(map[string]any)
	if e == nil {
		return 0
	}
	return int(e["code"].(float64))
}

func TestInitializeNegotiates(t *testing.T) {
	srv := server(t, &backend{})
	for asked, want := range map[string]string{
		"2025-06-18": "2025-06-18",
		"2025-11-25": "2025-11-25",
		"1999-01-01": mcpserver.LatestProtocolVersion,
	} {
		_, out := rpc(t, srv.URL, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": asked}}, nil)
		res := out["result"].(map[string]any)
		if res["protocolVersion"] != want {
			t.Errorf("asked %s, got %v, want %s", asked, res["protocolVersion"], want)
		}
		if res["serverInfo"].(map[string]any)["name"] != "nocturn" || res["instructions"] != "tools of a household" {
			t.Errorf("result = %v", res)
		}
		if _, ok := res["capabilities"].(map[string]any)["tools"]; !ok {
			t.Error("no tools capability")
		}
	}
}

func TestProtocolAnswers(t *testing.T) {
	b := &backend{}
	srv := server(t, b)
	status, out := rpc(t, srv.URL, map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"}, nil)
	if status != http.StatusAccepted || out != nil {
		t.Errorf("notification = %d %v, want 202 and no body", status, out)
	}
	if _, out := rpc(t, srv.URL, map[string]any{"jsonrpc": "2.0", "id": "p", "method": "ping"}, nil); out["id"] != "p" || out["result"] == nil {
		t.Errorf("ping = %v", out)
	}
	if _, out := rpc(t, srv.URL, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "resources/list"}, nil); errCode(out) != -32601 {
		t.Errorf("unknown method = %v, want -32601", out)
	}
	if _, out := rpc(t, srv.URL, []any{map[string]any{"jsonrpc": "2.0", "id": 3, "method": "ping"}}, nil); errCode(out) != -32600 {
		t.Errorf("batch = %v, want -32600", out)
	}
	if _, out := rpc(t, srv.URL, map[string]any{"jsonrpc": "2.0", "id": 4, "method": "tools/call", "params": map[string]any{"name": "nope"}}, nil); errCode(out) != -32602 {
		t.Errorf("unknown tool = %v, want -32602", out)
	}
	if len(b.calls) != 0 {
		t.Errorf("an unknown tool reached the backend: %v", b.calls)
	}
}

func TestToolsListAndCall(t *testing.T) {
	b := &backend{}
	srv := server(t, b)
	_, out := rpc(t, srv.URL, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}, nil)
	tools := out["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 2 {
		t.Fatalf("tools = %v", tools)
	}
	schema := tools[0].(map[string]any)["inputSchema"].(map[string]any)
	if schema["type"] != "object" || schema["properties"].(map[string]any)["text"].(map[string]any)["type"] != "string" {
		t.Errorf("schema = %v, want lowercase JSON Schema", schema)
	}
	if tools[1].(map[string]any)["inputSchema"].(map[string]any)["type"] != "object" {
		t.Error("a tool without parameters has no object schema")
	}

	_, out = rpc(t, srv.URL, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": map[string]any{"name": "echo", "arguments": map[string]any{"text": "hi"}}}, nil)
	res := out["result"].(map[string]any)
	if res["isError"] != false || res["content"].([]any)[0].(map[string]any)["text"] != `{"text":"hi"}` {
		t.Errorf("echo = %v", res)
	}
	// A tool's failure is a result the model sees, not a protocol error.
	_, out = rpc(t, srv.URL, map[string]any{"jsonrpc": "2.0", "id": 3, "method": "tools/call", "params": map[string]any{"name": "fail"}}, nil)
	res = out["result"].(map[string]any)
	if res["isError"] != true || !strings.Contains(fmt.Sprint(res["content"]), "gate: denied") {
		t.Errorf("fail = %v", out)
	}
	if b.calls[1] != "fail {}" {
		t.Errorf("missing arguments were not sent as {}: %v", b.calls)
	}
}

func TestHTTPEdges(t *testing.T) {
	srv := server(t, &backend{})
	res, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusMethodNotAllowed || res.Header.Get("Allow") != "POST" {
		t.Errorf("GET = %d, Allow %q", res.StatusCode, res.Header.Get("Allow"))
	}
	res, err = http.Post(srv.URL, "text/plain", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnsupportedMediaType {
		t.Errorf("text/plain = %d, want 415", res.StatusCode)
	}
	if status, _ := rpc(t, srv.URL, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"}, map[string]string{"MCP-Protocol-Version": "1999-01-01"}); status != http.StatusBadRequest {
		t.Errorf("unknown protocol version header = %d, want 400", status)
	}
	if _, out := rpc(t, srv.URL, "not an object", nil); errCode(out) != -32700 {
		t.Errorf("garbage = %v, want -32700", out)
	}
}

// nocturn's own MCP client, which follows the spec from the other side, works against this server
// end to end.
func TestInteropWithNocturnsClient(t *testing.T) {
	srv := server(t, &backend{})
	transport := func(ctx context.Context, body []byte, header http.Header) (*mcp.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header = header.Clone()
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
		if res.StatusCode/100 != 2 {
			res.Body.Close()
			return nil, fmt.Errorf("status %d", res.StatusCode)
		}
		return &mcp.Response{ContentType: res.Header.Get("Content-Type"), Header: res.Header, Body: res.Body}, nil
	}
	c := mcp.New(transport)
	ctx := context.Background()
	if err := c.Initialize(ctx); err != nil {
		t.Fatalf("Initialize: %v", err)
	}
	tools, err := c.ListTools(ctx)
	if err != nil || len(tools) != 2 || tools[0].Name != "echo" {
		t.Fatalf("ListTools = %v, %v", tools, err)
	}
	out, err := c.CallTool(ctx, "echo", json.RawMessage(`{"text":"over the wire"}`))
	if err != nil || out != `{"text":"over the wire"}` {
		t.Fatalf("CallTool = %q, %v", out, err)
	}
	if _, err := c.CallTool(ctx, "fail", nil); err == nil || !strings.Contains(err.Error(), "gate: denied") {
		t.Fatalf("a failing tool = %v, want its error", err)
	}
}
