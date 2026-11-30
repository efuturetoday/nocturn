package serve

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/view"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// openUnlockedWorkspace builds a workspace with a master key and one discover-mode MCP server, so its
// Accounts() orchestrator is live and List() has something to report.
func openUnlockedWorkspace(t *testing.T) *workspace.Registry {
	t.Helper()
	root := t.TempDir()
	srvDir := filepath.Join(root, workspace.DefaultWorkspace, "extensions", "acme")
	if err := os.MkdirAll(srvDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srvDir, "mcp.json"), []byte(`{"url":"https://acme.example/mcp","auth":"oauth"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	master, err := secret.DeriveMaster("pw", []byte("salt-16-bytes-!!"), secret.WithWorkFactor(10))
	if err != nil {
		t.Fatal(err)
	}
	h := workspace.Host{LLM: fakeLLM{}, Master: master, Log: slog.New(slog.DiscardHandler)}
	spaces, err := workspace.NewRegistry(h, root)
	if err != nil {
		t.Fatalf("workspace.NewRegistry: %v", err)
	}
	t.Cleanup(spaces.Close)
	return spaces
}

// auth.list reports a workspace's connectable discover-mode servers and their status through the
// live Accounts() orchestrator.
func TestAuth_List_ReportsConnectableAccounts(t *testing.T) {
	c := connWith(openUnlockedWorkspace(t))
	c.auth(context.Background(), "auth.list", []byte(`{"cmd":"auth.list","ws":"main"}`))

	msg := recv(t, c)
	accounts, ok := msg.(AuthAccounts)
	if !ok {
		t.Fatalf("message = %T, want AuthAccounts", msg)
	}
	if len(accounts.Accounts) != 1 || accounts.Accounts[0].Server != "acme" || accounts.Accounts[0].Connected {
		t.Fatalf("accounts = %+v, want one unconnected \"acme\"", accounts.Accounts)
	}
}

// A locked vault has no orchestrator, so an auth command fails closed rather than silently doing
// nothing — the operator learns the daemon must be unlocked.
func TestAuth_VaultLocked_FailsClosed(t *testing.T) {
	c := connWith(openWorkspace(t)) // Host without a Master
	c.auth(context.Background(), "auth.begin", []byte(`{"cmd":"auth.begin","ws":"main","server":"acme"}`))
	recvError(t, c, "vault locked")
}

func TestAuth_UnknownWorkspace_Errors(t *testing.T) {
	c := testConn()
	c.auth(context.Background(), "auth.list", []byte(`{"cmd":"auth.list","ws":"nope"}`))
	recvError(t, c, "unknown workspace")
}

func TestAuth_UnknownAction_Errors(t *testing.T) {
	c := testConn()
	c.auth(context.Background(), "auth.frobnicate", []byte(`{"cmd":"auth.frobnicate"}`))
	recvError(t, c, "unknown action")
}

// A discover-mode server nobody has signed in to goes out as "needs auth", the state the app offers
// its sign-in for, never as a failure carrying the injector's error about a missing secret.
func TestAuth_ServerNobodySignedInTo_ListsAsNeedsAuth(t *testing.T) {
	c := connWith(openUnlockedWorkspace(t))
	c.mcpCmd(context.Background(), "mcp.list", []byte(`{"cmd":"mcp.list","ws":"main"}`))

	list, ok := recv(t, c).(MCPList)
	if !ok || len(list.Items) != 1 {
		t.Fatalf("message = %+v, want the list of acme", list)
	}
	if got := list.Items[0]; got.State != view.MCPStateNeedsAuth || strings.Contains(got.Note, "not found") {
		t.Fatalf("acme = %+v, want needs auth", got)
	}
}
