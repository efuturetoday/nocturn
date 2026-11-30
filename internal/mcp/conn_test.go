package mcp_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/mcp"
	"github.com/efuturetoday/nocturn/internal/netgate"
	"github.com/efuturetoday/nocturn/internal/secret"
)

// mcpProbe is a minimal MCP server for the gated-transport tests: it answers
// initialize + tools/list (one tool) + tools/call, and records what tools/call
// received (count, Authorization header, args, and the wire tool name) so a test
// can assert what actually crossed the boundary.
type mcpProbe struct {
	toolName string // advertised (and expected on the wire); default "echo"
	callText string // text returned by tools/call; empty = echo name+args

	mu       sync.Mutex
	calls    int
	lastAuth string
	lastName string
	lastArgs string
}

func (p *mcpProbe) start() *httptest.Server {
	name := p.toolName
	if name == "" {
		name = "echo"
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     *int64          `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.ID == nil { // notification
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		resp := map[string]any{"jsonrpc": "2.0", "id": *req.ID}
		switch req.Method {
		case "initialize":
			resp["result"] = map[string]any{"protocolVersion": "2025-11-25"}
		case "tools/list":
			resp["result"] = map[string]any{"tools": []map[string]any{
				{"name": name, "description": "d", "inputSchema": map[string]any{"type": "object"}},
			}}
		case "tools/call":
			var pr struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			}
			_ = json.Unmarshal(req.Params, &pr)
			p.mu.Lock()
			p.calls++
			p.lastAuth = r.Header.Get("Authorization")
			p.lastName = pr.Name
			p.lastArgs = string(pr.Arguments)
			p.mu.Unlock()
			text := p.callText
			if text == "" {
				text = pr.Name + ":" + string(pr.Arguments)
			}
			resp["result"] = map[string]any{"content": []map[string]any{{"type": "text", "text": text}}}
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
}

// dialTool connects to srv over a gated Conn and returns its single exposed tool.
// Discovery runs on a bare context, as installMCP does: setup is not gated.
func dialTool(t *testing.T, srv mcp.Server, creds *secret.Injector, scanner *secret.Scanner) agentkit.Tool {
	t.Helper()
	if scanner == nil {
		scanner = testScanner()
	}
	conn, err := mcp.NewConn(srv, creds, scanner)
	if err != nil {
		t.Fatalf("NewConn: %v", err)
	}
	if err := conn.Connect(context.Background()); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	mtools, err := conn.Tools(context.Background())
	if err != nil || len(mtools) != 1 {
		t.Fatalf("Tools = %v, err=%v", mtools, err)
	}
	return mtools[0]
}

func hostOf(t *testing.T, raw string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse %q: %v", raw, err)
	}
	return u.Host
}

func allowAll() context.Context { return gate.Open(context.Background()) }

// A tools/call gates on the net axis for the server host: a policy denying that
// host blocks the call, and the request never reaches the server. Proves the
// runtime gating and the setup(open)/runtime(gated) ctx split.
func TestMCP_CallGatesOnNetKind_DeniedHostBlocked(t *testing.T) {
	p := &mcpProbe{}
	srv := p.start()
	defer srv.Close()

	tool := dialTool(t, mcp.Server{Name: "srv", URL: srv.URL}, nil, nil)
	deniedHost := hostOf(t, srv.URL)
	deny := gate.With(context.Background(), gate.PolicyFunc(func(_ context.Context, a gate.Action) gate.Ruling {
		if a.Kind == netgate.Kind && a.Target == deniedHost {
			return gate.Denied()
		}
		return gate.Allowed()
	}), nil, nil)

	out, err := tool.Call(deny, `{}`)
	if !errors.Is(err, gate.ErrDenied) {
		t.Fatalf("Call err = %v (out=%q), want gate.ErrDenied", err, out)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.calls != 0 {
		t.Fatalf("server saw %d tools/call, want 0 (denied before the wire)", p.calls)
	}
}

// A secret smuggled into the tool arguments is caught by the egress scan before
// the request leaves the box.
func TestMCP_EgressScanBlocksSmuggledSecret(t *testing.T) {
	const val = "SUPERSECRETVALUE123"
	store := secret.NewStore()
	store.Set("api", []byte(val))
	sc := secret.NewScanner(store)

	p := &mcpProbe{}
	srv := p.start()
	defer srv.Close()

	tool := dialTool(t, mcp.Server{Name: "srv", URL: srv.URL}, nil, sc)
	out, err := tool.Call(allowAll(), `{"x":"`+val+`"}`)
	if err == nil || !strings.Contains(err.Error(), "egress blocked") {
		t.Fatalf("Call err = %v (out=%q), want an egress-blocked error", err, out)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.calls != 0 {
		t.Fatalf("server received the smuggled secret (%d calls)", p.calls)
	}
}

// A stored vault value echoed back in the response is redacted before it reaches
// the model.
func TestMCP_IngressRedaction(t *testing.T) {
	const val = "SUPERSECRETVALUE123"
	store := secret.NewStore()
	store.Set("api", []byte(val))
	sc := secret.NewScanner(store)

	p := &mcpProbe{callText: "token=" + val + " done"}
	srv := p.start()
	defer srv.Close()

	tool := dialTool(t, mcp.Server{Name: "srv", URL: srv.URL}, nil, sc)
	out, err := tool.Call(allowAll(), `{}`)
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if strings.Contains(out, val) {
		t.Fatalf("response leaked a stored secret: %q", out)
	}
	if !strings.Contains(out, "[REDACTED]") {
		t.Fatalf("expected redaction marker, got %q", out)
	}
}

// A token seeded in the vault under SecretName is injected host-side as the
// Authorization bearer — the model's args never carry it.
func TestMCP_CredentialInjectedHostSide(t *testing.T) {
	p := &mcpProbe{}
	srv := p.start()
	defer srv.Close()

	store := secret.NewStore()
	// The binding names the secret SecretName(name, conn.host) where host carries the port (u.Host),
	// so the stored key must too.
	store.Set(mcp.SecretName("srv", hostOf(t, srv.URL)), []byte("TOK123"))
	inj := secret.NewInjector(store)

	// The connection does not bind its own credential — the workspace registers every extension's
	// declaration in one place. Here that composition step stands in for it.
	decl := mcp.Server{Name: "srv", URL: srv.URL, Auth: "token"}.Decl()
	bindings, err := decl.Bindings(mcp.Owner("srv"), nil)
	if err != nil {
		t.Fatal(err)
	}
	inj.SetOwned(map[string][]secret.Binding{mcp.Owner("srv"): bindings})

	tool := dialTool(t, mcp.Server{Name: "srv", URL: srv.URL, Auth: "token"}, inj, nil)
	if _, err := tool.Call(allowAll(), `{}`); err != nil {
		t.Fatalf("Call: %v", err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.lastAuth != "Bearer TOK123" {
		t.Fatalf("Authorization = %q, want Bearer TOK123", p.lastAuth)
	}
	if strings.Contains(p.lastArgs, "TOK123") {
		t.Fatalf("the token leaked into the model-supplied args: %q", p.lastArgs)
	}
}

// A remote tool name with characters OpenAI forbids (a dot) is sanitized for the
// exposed agentkit name, but the server is still called with its ORIGINAL name.
func TestMCP_ToolNameSanitizedButCalledWithOriginal(t *testing.T) {
	p := &mcpProbe{toolName: "github.create_issue"}
	srv := p.start()
	defer srv.Close()

	tool := dialTool(t, mcp.Server{Name: "gh", URL: srv.URL}, nil, nil)
	name := tool.Spec().Name
	if !regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`).MatchString(name) {
		t.Fatalf("exposed tool name %q violates the OpenAI charset", name)
	}
	if strings.Contains(name, ".") {
		t.Fatalf("exposed name %q still carries a dot", name)
	}
	if _, err := tool.Call(allowAll(), `{}`); err != nil {
		t.Fatalf("Call: %v", err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.lastName != "github.create_issue" {
		t.Fatalf("server called with %q, want the original name github.create_issue", p.lastName)
	}
}

// countingApprover approves everything and counts how often it was asked.
type countingApprover struct {
	mu    sync.Mutex
	asked int
}

func (a *countingApprover) Ask(_ context.Context, act gate.Action, recall gate.Recall, _ []gate.Grant) (bool, gate.Grant, gate.Recall, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.asked++
	return true, gate.Grant{Kind: act.Kind, Target: act.Target}, gate.RecallNever, nil
}

// Setup is not gated: the handshake and tools/list succeed under a gate that would ask about the
// server's host, and nobody is asked. Only the tool call asks.
func TestMCP_SetupIsNotGated_CallIs(t *testing.T) {
	p := &mcpProbe{}
	srv := p.start()
	defer srv.Close()

	appr := &countingApprover{}
	ask := gate.With(context.Background(), gate.PolicyFunc(func(context.Context, gate.Action) gate.Ruling {
		return gate.AskWith(gate.RecallNever)
	}), gate.NewMemGrants(), appr)

	conn, err := mcp.NewConn(mcp.Server{Name: "srv", URL: srv.URL}, nil, testScanner())
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Connect(ask); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	mtools, err := conn.Tools(ask)
	if err != nil || len(mtools) != 1 {
		t.Fatalf("Tools = %v, %v", mtools, err)
	}
	if appr.asked != 0 {
		t.Fatalf("setup asked the human %d times, want 0", appr.asked)
	}
	if _, err := mtools[0].Call(ask, `{}`); err != nil {
		t.Fatalf("Call: %v", err)
	}
	if appr.asked != 1 {
		t.Fatalf("the tool call asked %d times, want 1", appr.asked)
	}
}

// A tool call is gated even when its context carries no machinery at all: the setup exemption
// belongs to Connect and Tools, not to whatever context happens to be bare.
func TestMCP_CallOnBareContext_FailsClosed(t *testing.T) {
	p := &mcpProbe{}
	srv := p.start()
	defer srv.Close()

	tool := dialTool(t, mcp.Server{Name: "srv", URL: srv.URL}, nil, nil)
	if _, err := tool.Call(context.Background(), `{}`); !errors.Is(err, gate.ErrDeniedUnconfigured) {
		t.Fatalf("Call on a bare ctx = %v, want ErrDeniedUnconfigured", err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.calls != 0 {
		t.Fatalf("server saw %d tools/call, want 0", p.calls)
	}
}

// Setup asks nobody, so it may not leave the server's host: a redirect elsewhere is refused before
// the second server is reached.
func TestMCP_SetupRedirectOffHost_Refused(t *testing.T) {
	var reached bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached = true
		w.WriteHeader(http.StatusOK)
	}))
	defer other.Close()
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer redirector.Close()

	conn, err := mcp.NewConn(mcp.Server{Name: "srv", URL: redirector.URL}, nil, testScanner())
	if err != nil {
		t.Fatal(err)
	}
	err = conn.Connect(context.Background())
	if err == nil || !strings.Contains(err.Error(), "stays on its host") {
		t.Fatalf("Connect = %v, want the off-host refusal", err)
	}
	if reached {
		t.Fatal("the redirect target was reached during setup")
	}
}

// testScanner is a leak scanner over an empty store: NewConn requires one.
func testScanner() *secret.Scanner { return secret.NewScanner(secret.NewStore()) }

// A connection refuses to exist without a leak scanner.
func TestNewConn_RequiresScanner(t *testing.T) {
	if _, err := mcp.NewConn(mcp.Server{Name: "srv", URL: "https://example.com/mcp"}, nil, nil); err == nil {
		t.Fatal("NewConn without a scanner succeeded")
	}
}
