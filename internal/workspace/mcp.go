package workspace

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"sync"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/egress"
	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/mcp"
	"github.com/efuturetoday/nocturn/internal/secret"
)

// mcpSetupTimeout bounds the startup handshake + tools/list for one MCP server.
const mcpSetupTimeout = 30 * time.Second

// MCPStatus is one declared MCP server and what became of it. A server that failed is kept, with
// the reason: the absence of a server you configured is exactly what you opened this view to find,
// and a list that silently omits it cannot tell you.
type MCPStatus struct {
	Name  string
	URL   string
	State MCPState
	Tools int    // tools it contributed; 0 unless connected
	Note  string // why it is not connected, in the words the log used
	// Auth is how it authenticates: MCPAuthNone, MCPAuthToken, MCPAuthOAuth or MCPAuthSecret.
	Auth string
	// Secret is the alias of the secret it connects with, when Auth is MCPAuthSecret.
	Secret string
	// NeedsCredential says that choosing a secret would let it connect: it takes a token and none is
	// stored, or the secret it names is not there, may not go to its host, or its column does not
	// allow it.
	NeedsCredential bool
}

// How a server authenticates, as a surface shows it.
const (
	MCPAuthNone   = "none"
	MCPAuthToken  = "token"
	MCPAuthOAuth  = "oauth"
	MCPAuthSecret = "secret"
)

// MCPAuthOf is how srv authenticates.
func MCPAuthOf(srv mcp.Server) string {
	switch {
	case srv.Secret != "":
		return MCPAuthSecret
	case srv.OAuthMode() == mcp.AuthToken:
		return MCPAuthToken
	case srv.OAuthMode() == mcp.AuthNone:
		return MCPAuthNone
	default:
		return MCPAuthOAuth
	}
}

// MCPState is how far a server got.
type MCPState string

const (
	MCPConnected MCPState = "connected"
	// MCPConnecting is a server that is declared but has not been tried yet — the state between a
	// device adding one and the reload that runs its handshake. Neither "connected" nor "failed" is
	// true then, and picking either would be a claim nobody has checked.
	MCPConnecting MCPState = "connecting"
	// MCPNeedsAuth is not a failure but an errand: the server speaks OAuth and nobody has run
	// `nocturn auth <name>` yet.
	MCPNeedsAuth MCPState = "needs auth"
	MCPFailed    MCPState = "failed"
)

// installMCP connects the remote MCP servers declared in <dir>/mcp/*.json and folds each server's
// tools into the workspace toolset (as <server>_<tool>, refusing a name collision). Discovery
// (Connect + tools/list) is the connection's setup and is not gated — the operator declared the
// server, so the handshake to it is configuration, not a model action, and never prompts. Each tool
// is a node of the permission tree (mcp/<server>/<tool>), and a model-invoked call is decided there,
// per tool, before it reaches the server. A server
// that fails to load/connect/list is logged and skipped, never bricking the workspace (like a flaky
// plugin). Credentials are token (a bearer the operator seeded in the vault under mcp.SecretName)
// or public.
// It reports one MCPStatus per DECLARED server, connected or not: a server that was configured and
// did not come up is the single most useful thing this list can say, and a count cannot say it.
//
// The handshakes run CONCURRENTLY, and that is not an optimisation — it is what keeps one unreachable
// server from holding up everything else. Each is bounded by mcpSetupTimeout on its own, so the wall
// clock is max(timeouts) rather than their sum; sequentially, three declared servers behind a
// black-holing host cost a minute and a half before a workspace finished opening.
//
// Only the handshakes are concurrent. Folding the results into the toolset stays sequential, in the
// sorted declaration order Set.All gives, for two reasons that are really one: the toolset is a plain
// map, so concurrent writes would be a data race, and the collision rule is "first wins" — deciding
// it from goroutines would make WHICH server keeps a contested name depend on scheduling. Each
// goroutine writes exactly one element of results, which are distinct memory locations and need no
// lock. The two things they share are safe by construction: secret.Injector is mutex-guarded, and
// Scanner is documented as shareable across concurrent scans.
//
// A server's tools are mapped to targets by the owner's mapping in its mcp.json, else the publisher's
// in its manifest.json (published, by server name); a tool with neither gets a proposal from its
// schema, recorded in proposals and logged, and is decided whole. A tool's readOnlyHint picks its
// default in the chat column only.
func (p pass) installMCP(toolset, extra agentkit.ToolSet, nodes *layerBuilder, servers []mcp.Server,
	published map[string]map[string]extension.Target, proposals map[string][]TargetProposal) []MCPStatus {
	log := p.log.With("component", "mcp")
	// An empty list, never nil: this goes out on the wire, where nil is JSON null and an empty
	// slice is [] — and a client rendering "no servers" should not have to handle both.
	if len(servers) == 0 {
		return []MCPStatus{}
	}

	results := make([]mcpResult, len(servers))
	var wg sync.WaitGroup
	for i, srv := range servers {
		wg.Go(func() { results[i] = p.connectServer(srv, published[srv.Name], log) })
	}
	wg.Wait()

	out := make([]MCPStatus, 0, len(results))
	for _, r := range results {
		st := r.status
		if len(r.tools) > 0 {
			if clash := firstClash(toolset, r.tools); clash != "" {
				log.Warn("mcp tool name collides, skipping server", "server", st.Name, "tool", clash)
				st.State, st.Note = MCPFailed, "tool name "+clash+" already taken"
			} else {
				host := ""
				if u, err := url.Parse(st.URL); err == nil {
					host = u.Host // the host the connection's egress names, port included
				}
				for _, t := range r.tools {
					toolset[t.Spec().Name], extra[t.Spec().Name] = t.Tool, t.Tool
					nodes.mcpTool(st.Name, host, t.Spec().Name, t.Target.Type, t.ReadOnly)
					nodes.mapped(t.Spec().Name, t.Target)
					if t.Proposed.Mapped() {
						p.propose(proposals, st.Name, t.Remote, t.Proposed)
					}
				}
				log.Debug("mcp server connected", "server", st.Name, "tools", len(r.tools))
			}
		}
		out = append(out, st)
	}
	return out
}

// mcpResult is what one server's handshake produced: its status, and the tools to fold in if it got
// that far. The fold is the caller's, so this stage touches nothing shared.
type mcpResult struct {
	status MCPStatus
	tools  []mcp.Tool
}

// connectServer runs one server's handshake to a verdict. It is pure with respect to the workspace:
// everything it learns comes back in the result.
func (p pass) connectServer(srv mcp.Server, published map[string]extension.Target, log *slog.Logger) mcpResult {
	st := MCPStatus{Name: srv.Name, URL: srv.URL, State: MCPFailed, Auth: MCPAuthOf(srv), Secret: srv.Secret}
	if u, err := url.Parse(srv.URL); err == nil && srv.Secret != "" && p.named != nil {
		st.NeedsCredential = !p.named.connectionReady(srv.Name, srv.Secret, u)
	}
	var opts []egress.Option
	if p.named != nil {
		opts = append(opts, egress.WithSecrets(p.named))
	}
	conn, err := mcp.NewConn(srv, p.injector, p.scanner, opts...)
	if err != nil {
		log.Warn("mcp server skipped (bad config)", "server", srv.Name, "err", err)
		st.Note = "bad config: " + err.Error()
		return mcpResult{status: st}
	}
	conn.SetLogger(log)
	conn.SetPublishedTargets(published)
	// No gate machinery here: Connect and Tools are setup, which the connection does not gate (see
	// installMCP). The tools they return check the gate of the turn that later calls them.
	ctx, cancel := context.WithTimeout(context.Background(), mcpSetupTimeout)
	defer cancel()
	tools, err := connectMCP(ctx, conn)
	if err != nil {
		if _, needAuth := errors.AsType[*mcp.AuthRequiredError](err); needAuth {
			// The server wants OAuth and isn't authorized yet — not a failure, an action for the
			// operator. The daemon cannot open a browser; the flow runs from the CLI or the app.
			log.Info("mcp server needs authorization", "server", srv.Name, "action", "run: nocturn auth "+srv.Name)
			st.State, st.Note = MCPNeedsAuth, "run: nocturn auth "+srv.Name
		} else {
			log.Warn("mcp server skipped", "server", srv.Name, "err", err)
			st.Note = err.Error()
			if ce, ok := errors.AsType[*secret.CredentialError](err); ok && st.Auth == MCPAuthToken &&
				errors.Is(ce.Err, secret.ErrNotFound) {
				st.NeedsCredential = true
			}
		}
		return mcpResult{status: st}
	}
	st.State, st.Tools = MCPConnected, len(tools)
	return mcpResult{status: st, tools: tools}
}

// firstClash names the first of tools whose name the toolset already holds, or "" if none does.
func firstClash(toolset agentkit.ToolSet, tools []mcp.Tool) string {
	for _, t := range tools {
		if _, dup := toolset[t.Spec().Name]; dup {
			return t.Spec().Name
		}
	}
	return ""
}

// publishedTargets are the publishers' target mappings of every installed extension that declares
// some, by extension name: what each manifest.json says of its server's tools.
func publishedTargets(exts []installed) map[string]map[string]extension.Target {
	out := map[string]map[string]extension.Target{}
	for _, e := range exts {
		if len(e.Decl.Targets) > 0 {
			out[e.Name] = e.Decl.Targets
		}
	}
	return out
}

// connectMCP performs one server's discovery (handshake + tools/list) on the setup ctx.
func connectMCP(ctx context.Context, conn *mcp.Conn) ([]mcp.Tool, error) {
	if err := conn.Connect(ctx); err != nil {
		return nil, err
	}
	return conn.Tools(ctx)
}
