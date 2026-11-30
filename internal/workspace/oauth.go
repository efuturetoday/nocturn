package workspace

import (
	"log/slog"
	"net/url"
	"path/filepath"

	"golang.org/x/oauth2"

	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/mcp"
	"github.com/efuturetoday/nocturn/internal/mcp/authflow"
	"github.com/efuturetoday/nocturn/internal/plugin"
	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/secret/oauth"
)

// This file wires a workspace's OAuth credentials: which providers its plugins and MCP servers
// declare, and how a stored token becomes a refreshing source on the injector. Storing tokens and
// records is oauth's (oauth.StoreToken, oauth.Record), where they are kept is extension's
// (extension.ShardTokens), and which client a provider uses is oauth.ChooseClient. What is left here
// is the composition: the two sources, and the injector.
//
// It is separate from secrets.go because the two answer different questions. That file assembles the
// vault and the resolution store, built once. This one is discovery-shaped: which plugins and MCP
// servers exist right now decides which providers there are, so registerOAuth runs on every pass.

// OAuthProvider is one authorizable OAuth provider a workspace exposes, plugin or MCP alike: the
// provider name (`nocturn auth <name>`), its owner-namespaced secret name, and the flow's endpoints.
type OAuthProvider struct {
	Name         string
	SecretName   string
	AuthURL      string
	TokenURL     string
	ClientID     string
	ClientSecret string
	Scopes       []string
}

// Declared is the provider's Record as its declaration gives it, before a stored or typed client is
// chosen (oauth.ChooseClient).
func (p OAuthProvider) Declared() oauth.Record {
	return oauth.Record{
		AuthURL:      p.AuthURL,
		TokenURL:     p.TokenURL,
		ClientID:     p.ClientID,
		ClientSecret: p.ClientSecret,
		Scopes:       p.Scopes,
	}
}

// DiscoverOAuth aggregates the OAuth providers a single workspace declares — its plugins' and its
// MCP servers' — each already carrying its owner-namespaced secret name. Every source owns its own
// config parsing and key derivation (plugin.DiscoverOAuth, mcp.DiscoverOAuth); this only adapts them
// to the shared descriptor.
func DiscoverOAuth(wsDir string) []OAuthProvider {
	var out []OAuthProvider
	for _, p := range plugin.DiscoverOAuth(wsDir) {
		out = append(out, OAuthProvider(p))
	}
	for _, p := range mcp.DiscoverOAuth(wsDir) {
		out = append(out, OAuthProvider(p))
	}
	return out
}

// The adapters this composition hands to the injector and the token flows, whose packages do not
// import the port they play.
var (
	_ secret.Resolver  = (*oauth.Source)(nil)
	_ oauth.TokenStore = (*secret.Vault)(nil)
	_ oauth.TokenStore = extension.ShardTokens{}
)

// registerOAuth wires a refreshing token source for each of the workspace's OAuth providers that
// already has a stored token, so the injector yields a live access token (refreshing on expiry). The
// token lives in the owning extension's shard; a refresh persists it back there. Providers not yet
// authorized are left alone — their requests fail closed until `nocturn auth <name>` runs.
func registerOAuth(injector *secret.Injector, tokens oauth.TokenStore, wsDir string, log *slog.Logger) {
	reg := registrar{injector: injector, tokens: tokens, log: log.With("component", "oauth")}
	// Plugin OAuth: endpoints from the manifest, no resource indicator (not an MCP resource). A client
	// stored at `nocturn auth` time wins over the manifest's (oauth.ChooseClient): a plugin from the
	// catalog often cannot carry one, so the person supplies theirs once.
	for _, p := range plugin.DiscoverOAuth(wsDir) {
		reg.wire(p.SecretName, p.Name, oauth.ChooseClient(OAuthProvider(p).Declared(), tokens, p.SecretName, "", ""))
	}
	// MCP OAuth: a manual block's endpoints from config, or a persisted record from discovery. Both
	// carry the RFC 8707 resource (the server's canonical URI) so refresh stays audience-bound.
	for _, srv := range mcp.Discover(filepath.Join(wsDir, extension.Dir), nil).All() {
		sn, ok := mcpSecretName(srv)
		if !ok {
			continue
		}
		switch srv.OAuthMode() {
		case mcp.AuthManual:
			// The client kept in the server's shard (where an add from a device puts its secret) wins
			// over the declaration, as at sign-in.
			resource, _ := authflow.CanonicalResource(srv.URL)
			rec := oauth.ChooseClient(oauth.Record{
				AuthURL:      srv.OAuth.AuthURL,
				TokenURL:     srv.OAuth.TokenURL,
				ClientID:     srv.OAuth.ClientID,
				ClientSecret: srv.OAuth.ClientSecret,
				Scopes:       srv.OAuth.Scopes,
			}, tokens, sn, "", "")
			rec.Resource = resource
			reg.wire(sn, srv.Name, rec)
		case mcp.AuthDiscover:
			if rec, ok := oauth.LoadRecord(tokens, sn); ok {
				reg.wire(sn, srv.Name, rec)
			}
		}
	}
}

// registrar carries what every provider in one registration run shares — where to install the
// source, where its token lives, and where to say so — so wire's own signature is about the provider.
type registrar struct {
	injector *secret.Injector
	tokens   oauth.TokenStore
	log      *slog.Logger
}

// wire installs a refreshing token source for one provider IF a token is stored (else it is not yet
// authorized and stays fail-closed). A refresh persists the new token back to the same shard.
func (r registrar) wire(secretName, display string, rec oauth.Record) {
	if _, stored := r.tokens.Get(secretName); !stored {
		return
	}
	tok, ok := oauth.LoadToken(r.tokens, secretName)
	if !ok {
		r.log.Warn("oauth: stored token unreadable", "provider", display)
		return
	}
	cfg := oauth.Provider(rec.AuthURL, rec.TokenURL, rec.ClientID, rec.ClientSecret, rec.Scopes...)
	r.injector.SetResolver(secretName, oauth.NewSource(cfg, tok, rec.Resource, func(t *oauth2.Token) {
		if err := oauth.StoreToken(r.tokens, secretName, t); err != nil {
			r.log.Warn("oauth: persist refreshed token", "provider", secretName, "err", err)
		}
	}))
	r.log.Info("oauth: token source registered", "provider", display)
}

// mcpSecretName derives the owner+host-bound secret name for a server (false on a bad URL).
func mcpSecretName(srv mcp.Server) (string, bool) {
	u, err := url.Parse(srv.URL)
	if err != nil || u.Host == "" {
		return "", false
	}
	return mcp.SecretName(srv.Name, u.Host), true
}
