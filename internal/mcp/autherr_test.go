package mcp_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"golang.org/x/oauth2"

	"github.com/efuturetoday/nocturn/internal/mcp"
	"github.com/efuturetoday/nocturn/internal/secret"
)

// A 401 from an MCP server surfaces as a typed AuthRequiredError whose message tells
// the operator exactly what to run, and which errors.As can pick out of a wrapped chain.
func TestAuthRequiredError(t *testing.T) {
	err := error(&mcp.AuthRequiredError{Server: "github", ResourceMetadata: "https://api.githubcopilot.com/.well-known/oauth-protected-resource"})
	if !strings.Contains(err.Error(), "nocturn auth github") {
		t.Errorf("error message must be actionable: %q", err.Error())
	}
	wrapped := errors.Join(errors.New("connect failed"), err)
	var got *mcp.AuthRequiredError
	if !errors.As(wrapped, &got) || got.Server != "github" {
		t.Errorf("AuthRequiredError must be recoverable via errors.As, got %+v", got)
	}
}

// resolverFunc is a credential source in a line: what an OAuth token source answers.
type resolverFunc func() ([]byte, error)

func (f resolverFunc) Value(context.Context) ([]byte, error) { return f() }

// oauthConn is a connection to a server that answers anything with 200 and counts what reached it,
// with the server's own declared credential bound as the workspace binds it, and its value coming
// from src (nil: the static store read of a store that holds nothing, i.e. nobody signed in).
func oauthConn(t *testing.T, srv mcp.Server, src secret.Resolver) (*mcp.Conn, *atomic.Int32) {
	t.Helper()
	var reached atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(api.Close)
	srv.URL = api.URL + "/mcp"

	inj := secret.NewInjector(secret.NewStore())
	bindings, err := srv.Decl().Bindings(mcp.Owner(srv.Name), nil)
	if err != nil {
		t.Fatal(err)
	}
	inj.SetOwned(map[string][]secret.Binding{mcp.Owner(srv.Name): bindings})
	if src != nil {
		inj.SetResolver(mcp.SecretName(srv.Name, hostOf(t, srv.URL)), src)
	}
	conn, err := mcp.NewConn(srv, inj, testScanner())
	if err != nil {
		t.Fatal(err)
	}
	return conn, &reached
}

// A server that signs in with OAuth and has no token yet needs a sign-in, which is what the daemon
// shows; it is not a failure, and nothing is sent: a request without the credential it declares is
// not one the connection makes, so the server never sees an unauthenticated call.
func TestMCP_OAuthNotSignedIn_NeedsAuthAndSendsNothing(t *testing.T) {
	for _, srv := range []mcp.Server{
		{Name: "notion", Auth: "oauth"},
		{Name: "acme", OAuth: &mcp.OAuthDecl{ClientID: "c", Scopes: []string{"read"}}},
	} {
		conn, reached := oauthConn(t, srv, nil)
		err := conn.Connect(context.Background())
		if ar, ok := errors.AsType[*mcp.AuthRequiredError](err); !ok || ar.Server != srv.Name {
			t.Errorf("%s: Connect = %v, want AuthRequiredError", srv.Name, err)
		}
		if n := reached.Load(); n != 0 {
			t.Errorf("%s: the server saw %d requests, want none", srv.Name, n)
		}
	}
}

// A grant the authorization server no longer honours (a revoked or expired refresh token) needs a
// sign-in again; a token endpoint that merely fails does not, and stays the error it is.
func TestMCP_OAuthRefresh_InvalidGrantNeedsAuth_OtherFailuresDoNot(t *testing.T) {
	revoked := resolverFunc(func() ([]byte, error) {
		return nil, &oauth2.RetrieveError{ErrorCode: "invalid_grant"}
	})
	conn, _ := oauthConn(t, mcp.Server{Name: "notion", Auth: "oauth"}, revoked)
	if err := conn.Connect(context.Background()); !isAuthRequired(err) {
		t.Errorf("revoked grant: Connect = %v, want AuthRequiredError", err)
	}

	down := resolverFunc(func() ([]byte, error) {
		return nil, &oauth2.RetrieveError{Response: &http.Response{StatusCode: http.StatusBadGateway}}
	})
	conn, reached := oauthConn(t, mcp.Server{Name: "notion", Auth: "oauth"}, down)
	err := conn.Connect(context.Background())
	if err == nil || isAuthRequired(err) {
		t.Errorf("token endpoint down: Connect = %v, want the failure itself", err)
	}
	if reached.Load() != 0 {
		t.Error("a request left without the credential it declares")
	}
}

// A static token nobody seeded is not a sign-in: `nocturn auth` cannot fix it, so it stays the
// error that names the missing secret.
func TestMCP_TokenNotSeeded_IsNotASignIn(t *testing.T) {
	conn, _ := oauthConn(t, mcp.Server{Name: "srv", Auth: "token"}, nil)
	err := conn.Connect(context.Background())
	if isAuthRequired(err) || !errors.Is(err, secret.ErrNotFound) {
		t.Fatalf("Connect = %v, want the missing secret, not a sign-in", err)
	}
}

func isAuthRequired(err error) bool {
	_, ok := errors.AsType[*mcp.AuthRequiredError](err)
	return ok
}
