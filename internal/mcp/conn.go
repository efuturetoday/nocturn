// conn.go is the gated connection layer for remote MCP servers: it puts this
// package's pure protocol Client behind the SAME security boundary as every
// other outbound effect. The Client is protocol-only (stdlib-only, injected
// Transport); the Conn here supplies the transport — every JSON-RPC POST goes out
// through internal/egress, the same guard http_read and http_write use: leak scan,
// host-owned credential injection (owner "ext:<server>"), redirect checks and
// ingress redaction, streamed line by line for Server-Sent Events.
//
// The gate decides what the MODEL does, so it guards tools/call: an http.write on
// the net host-allowlist (ADR-9), gated on netgate.Kind + the server host. The
// connection's own setup — the handshake and tools/list, run by Connect and Tools
// against a server the operator declared — is configuration, not a model action,
// and is not gated; it may not leave the server's host either. A remote MCP tool
// is therefore unreachable without clearing the gate, and a connection can only
// ever reach its own host.
package mcp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"

	"golang.org/x/oauth2"

	"github.com/efuturetoday/nocturn/internal/egress"
	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/mcp/authflow"
	"github.com/efuturetoday/nocturn/internal/secret"
)

// maxResponseBytes caps how much of an MCP response is read (both content
// types) — the same bound as the net tool.
const maxResponseBytes = 10 << 20 // 10 MiB

// AuthRequiredError is returned when a server wants OAuth and nobody has signed in: it
// answered 401 (the MCP authorization spec), or its declared OAuth credential has no
// token yet, or its grant was revoked, in which case no request was sent at all. It
// carries the resource-metadata URL from a 401's WWW-Authenticate challenge, when there
// was one, so a caller can point the operator at `nocturn auth <server>`. The daemon
// treats it as "not connected yet, needs auth", not a hard failure.
type AuthRequiredError struct {
	Server           string
	ResourceMetadata string
}

func (e *AuthRequiredError) Error() string {
	return fmt.Sprintf("mcp: %s needs authorization — run: nocturn auth %s", e.Server, e.Server)
}

// credentialName is the one credential a server config can declare: the
// server's own bearer, injected host-side as "Authorization: Bearer …".
const credentialName = "oauth"

// Owner is the credential-injection owner id for the extension this server belongs
// to: "ext:<name>", its folder. A folder that declares this server and ships the
// skill explaining it is one extension with one owner.
func Owner(name string) string { return extension.Owner(name) }

// SecretName is the vault key (and binding secret name) for a server's bearer:
// the shared extension key, "mcp:<name>@<host>/oauth". Host-binding is a
// security boundary — re-point the same-named server at a different host and the
// key changes, so the token issued for the old one is not found — and it is now
// the rule for every kind rather than this one's own.
func SecretName(name, host string) string {
	return extension.SecretName(Owner(name), host, credentialName)
}

// Conn is a gated connection to one remote MCP server. Its transport is the ONE
// path any byte takes to the server; every tool call gates on the net axis for
// the server's own host, so the connection can never reach anywhere else.
type Conn struct {
	server Server
	egress *egress.Guard
	log    *slog.Logger // protocol/transport trace; nil = silent

	host   string
	client *Client

	// published are the publisher's target mappings (the extension's manifest.json), under the
	// server's own in Server.Targets.
	published map[string]extension.Target
}

// NewConn builds a gated connection to srv. It parses the server host, and — if
// the server declares a credential (OAuth, or a static token) — binds its
// host-owned Bearer under owner "mcp:<name>". The binding only names the secret;
// the value is resolved at injection time (a refreshing OAuth source, or the
// static token the operator seeded in the vault). No I/O happens here; Connect
// performs the handshake. The scanner is required (egress.New); creds may be nil; opts configure the
// guard (egress.WithSecrets, for a server that names a secret).
func NewConn(srv Server, creds *secret.Injector, scanner *secret.Scanner, opts ...egress.Option) (*Conn, error) {
	u, err := url.Parse(srv.URL)
	if err != nil || u.Hostname() == "" {
		return nil, fmt.Errorf("mcp: server %q: bad url %q", srv.Name, srv.URL)
	}
	// host carries the port when the URL states one, exactly like net.go's u.Host — so an MCP server
	// and http_read/http_write share ONE grant target (ADR-9). For a normal https URL (implicit 443)
	// u.Host == u.Hostname(), so the common case is identical either way.
	guard, err := egress.New(creds, scanner, opts...)
	if err != nil {
		return nil, fmt.Errorf("mcp: server %q: %w", srv.Name, err)
	}
	c := &Conn{server: srv, egress: guard, log: slog.New(slog.DiscardHandler), host: u.Host}
	c.client = New(c.transport)
	// The server's bearer is NOT bound here. What a credential-bearing mode declares is Server.Decl,
	// and the workspace registers every extension's declaration in one place — including this one.
	// Binding it from the connection looked like ownership and was not: nothing ever removed it, so
	// each reload appended another copy and a removed server kept injecting until the process ended.
	return c, nil
}

// setupKey marks a context as the connection's own setup (Connect, Tools). It is unexported, so only
// this package can set it: every context that does not carry it — every tool call — meets the gate.
type setupKey struct{}

// setup marks ctx as setup traffic: the handshake and tools/list to the server the operator declared.
func setup(ctx context.Context) context.Context { return context.WithValue(ctx, setupKey{}, true) }

// isSetup reports whether ctx was marked by setup.
func isSetup(ctx context.Context) bool {
	on, _ := ctx.Value(setupKey{}).(bool)
	return on
}

// SetLogger attaches the protocol/transport trace logger (nil ignored), tagging every line with the
// server name. Call at construction, before Connect.
func (c *Conn) SetLogger(l *slog.Logger) {
	if l != nil {
		c.log = l.With("server", c.server.Name)
	}
}

// SetPublishedTargets hands the connection the publisher's target mappings for the server's tools, by
// the server's own tool name: what the extension's manifest.json declares. The owner's mapping in the
// server declaration wins for a tool both name. Call at construction, before Tools.
func (c *Conn) SetPublishedTargets(m map[string]extension.Target) { c.published = m }

// targetOf is the mapping in force for one of the server's tools: the owner's, else the publisher's.
func (c *Conn) targetOf(tool string) extension.Target {
	if t, ok := c.server.Targets[tool]; ok {
		return t
	}
	return c.published[tool]
}

// transport is the HTTP leg under the protocol client, and the SOLE place the
// credential owner enters the request context — every protocol message
// (initialize, tools/list, tools/call) goes out here through the egress guard.
// Everything but setup is gated on netgate.Kind for the server's host first; setup
// (Connect, Tools) is the operator's configuration, goes out ungated and may not
// leave the server's host.
func (c *Conn) transport(ctx context.Context, body []byte, header http.Header) (*Response, error) {
	// Owner-scope the credential: only THIS server's bearer (or an unowned app default) rides along.
	ctx = secret.WithOwner(ctx, Owner(c.server.Name))
	c.log.Debug("mcp request", "host", c.host, "req_bytes", len(body))
	resp, err := c.egress.Do(ctx, egress.Request{
		Method:  http.MethodPost,
		URL:     c.server.URL,
		Header:  header,
		Body:    body,
		Limit:   maxResponseBytes,
		Stream:  true, // a response may be Server-Sent Events, parsed as it arrives
		Ungated: isSetup(ctx),
		// The server's own secret, decided in its own column (the owner on ctx), never asked.
		As:         c.server.Secret,
		Connection: c.server.Secret != "",
	})
	if err != nil {
		if c.signInNeeded(err) {
			// Nothing was sent: the server's own OAuth credential is declared and has no token
			// that works, and a request without it is not one this connection makes.
			c.log.Info("mcp server needs sign-in", "err", err)
			return nil, &AuthRequiredError{Server: c.server.Name}
		}
		c.log.Warn("mcp request failed", "host", c.host, "err", err)
		return nil, err
	}
	// A non-2xx is a server rejection (distinct from a network failure, where no response arrived).
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		wwwAuth := resp.Header.Get("WWW-Authenticate")
		resp.Body.Close()
		// A 401 means the server wants OAuth (the MCP authorization spec). Surface it as a typed,
		// actionable error — parse the WWW-Authenticate challenge for the resource-metadata URL — so
		// the daemon logs "run nocturn auth <server>" instead of an opaque rejection. The daemon can't
		// open a browser; the interactive flow is `nocturn auth`.
		if resp.StatusCode == http.StatusUnauthorized {
			rm, _ := authflow.ParseWWWAuthenticate(wwwAuth)
			c.log.Warn("mcp server needs authorization", "server", c.server.Name, "resource_metadata", rm)
			return nil, &AuthRequiredError{Server: c.server.Name, ResourceMetadata: rm}
		}
		c.log.Warn("mcp server rejected", "host", c.host, "status", resp.StatusCode)
		return nil, fmt.Errorf("mcp: %s: server rejected the request (HTTP %d)", c.server.Name, resp.StatusCode)
	}
	c.log.Debug("mcp response", "status", resp.StatusCode, "content_type", resp.Header.Get("Content-Type"))
	// The body is already ingress-redacted line by line and capped: a stored secret echoed back
	// never reaches the model, whichever shape (one JSON object, or SSE frames) the server chose.
	return &Response{
		ContentType: resp.Header.Get("Content-Type"),
		Header:      resp.Header,
		Body:        resp.Body,
	}, nil
}

// signInNeeded reports whether err is this server's own OAuth credential failing for want of a
// sign-in: no token stored under it yet, or a refresh the authorization server answered with
// invalid_grant (the grant was revoked or has expired; RFC 6749 section 5.2). Any other failure of
// it, a token endpoint that is down among them, stays the error it is.
func (c *Conn) signInNeeded(err error) bool {
	if mode := c.server.OAuthMode(); mode != AuthDiscover && mode != AuthManual {
		return false
	}
	ce, ok := errors.AsType[*secret.CredentialError](err)
	if !ok || ce.Secret != SecretName(c.server.Name, c.host) {
		return false
	}
	if errors.Is(ce.Err, secret.ErrNotFound) {
		return true
	}
	re, ok := errors.AsType[*oauth2.RetrieveError](ce.Err)
	return ok && re.ErrorCode == "invalid_grant"
}
