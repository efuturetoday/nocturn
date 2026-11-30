package serve

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/auth"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// yesPerson approves every ask, remembered as long as allowed, and records them.
type yesPerson struct {
	mu    sync.Mutex
	asked []gate.Action
}

func (p *yesPerson) Ask(_ context.Context, a gate.Action, ceiling gate.Recall, _ []gate.Grant) (bool, gate.Grant, gate.Recall, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked = append(p.asked, a)
	return true, gate.Grant{Kind: a.Kind, Target: a.Target}, ceiling, nil
}

// mcpFixture is a registry whose main workspace exposed exposed before the permission tree (nil = no
// mcp-server.json), and a device store holding an agent and an appliance.
func mcpFixture(t *testing.T, exposed []string) (spaces *workspace.Registry, devices *auth.Store, agent, appliance string, person *yesPerson) {
	t.Helper()
	root := t.TempDir()
	if exposed != nil {
		dir := filepath.Join(root, workspace.DefaultWorkspace)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(map[string]any{"tools": exposed})
		if err := os.WriteFile(filepath.Join(dir, "mcp-server.json"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	devices = testStore(t)
	agent, err := devices.Mint("claude", agentClass())
	if err != nil {
		t.Fatal(err)
	}
	appliance, err = devices.Mint("hallway", auth.ClassAppliance)
	if err != nil {
		t.Fatal(err)
	}
	// The workspace opens after the devices are paired, so mcp-server.json is carried into the
	// agent's column when it does.
	person = &yesPerson{}
	spaces, err = workspace.NewRegistry(workspace.Host{LLM: fakeLLM{}, Approver: person, Log: slog.New(slog.DiscardHandler),
		RemoteDevices: RemoteAgents(devices)}, root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(spaces.Close)
	return spaces, devices, agent, appliance, person
}

func mcpCall(t *testing.T, spaces *workspace.Registry, devices *auth.Store, bearer, ws string, msg any) *httptest.ResponseRecorder {
	t.Helper()
	raw, _ := json.Marshal(msg)
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(string(raw)))
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	if ws != "" {
		req.SetPathValue("ws", ws)
	}
	rec := httptest.NewRecorder()
	handleMCP(rec, req, spaces, devices, "test", slog.New(slog.DiscardHandler))
	return rec
}

var listTools = map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}

func TestMCP_WhoMayCall(t *testing.T) {
	spaces, devices, agent, appliance, _ := mcpFixture(t, []string{"time_now"})
	if rec := mcpCall(t, spaces, devices, "", "", listTools); rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") == "" {
		t.Errorf("no bearer: %d", rec.Code)
	}
	if rec := mcpCall(t, spaces, devices, "not-a-bearer", "", listTools); rec.Code != http.StatusUnauthorized {
		t.Errorf("unknown bearer: %d", rec.Code)
	}
	if rec := mcpCall(t, spaces, devices, appliance, "", listTools); rec.Code != http.StatusForbidden {
		t.Errorf("an appliance: %d, want 403", rec.Code)
	}
	if rec := mcpCall(t, spaces, devices, agent, "", listTools); rec.Code != http.StatusOK {
		t.Errorf("an agent: %d %s", rec.Code, rec.Body)
	}
	if rec := mcpCall(t, spaces, devices, agent, "nope", listTools); rec.Code != http.StatusNotFound {
		t.Errorf("an unknown workspace: %d, want 404", rec.Code)
	}
}

func TestMCP_NothingExposedIsNotFound(t *testing.T) {
	spaces, devices, agent, _, _ := mcpFixture(t, nil)
	if rec := mcpCall(t, spaces, devices, agent, "", listTools); rec.Code != http.StatusNotFound {
		t.Fatalf("a workspace exposing nothing: %d, want 404", rec.Code)
	}
}

// The exposed tools are listed, and a call is decided in the device's column: it is asked, every
// time, since no answer is remembered for a remote device.
func TestMCP_ListAndCall(t *testing.T) {
	spaces, devices, agent, _, person := mcpFixture(t, []string{"time_now"})
	rec := mcpCall(t, spaces, devices, agent, workspace.DefaultWorkspace, listTools)
	var list struct {
		Result struct {
			Tools []struct{ Name string } `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list.Result.Tools) != 1 || list.Result.Tools[0].Name != "time_now" {
		t.Fatalf("tools/list = %s", rec.Body)
	}

	call := map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": map[string]any{"name": "time_now"}}
	rec = mcpCall(t, spaces, devices, agent, "", call)
	var res struct {
		Result struct {
			IsError bool                    `json:"isError"`
			Content []struct{ Text string } `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.Result.IsError || len(res.Result.Content) != 1 {
		t.Fatalf("tools/call = %s", rec.Body)
	}
	if len(person.asked) != 1 || person.asked[0].Kind != "time_now" {
		t.Fatalf("asked %v, want time_now", person.asked)
	}
	// Not remembered: the second call asks again.
	mcpCall(t, spaces, devices, agent, "", call)
	if len(person.asked) != 2 {
		t.Fatalf("asked %v, want twice", person.asked)
	}
}
