package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/mcp"
)

// `nocturn auth <server>` must find a discover-mode server where the workspace keeps it: in the
// extensions tree. It looked in a top-level mcp/ folder the tree replaced, so the command reported "no
// OAuth provider" for every such server while the app's path, which looked in the right place, worked.
func TestIsDiscoverServer_LooksInTheExtensionsTree(t *testing.T) {
	ws := t.TempDir()
	dir := filepath.Join(ws, extension.Dir, "acme")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mcp.json"), []byte(`{"url":"https://acme.example/mcp","auth":"oauth"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if !isDiscoverServer(ws, "acme") {
		t.Fatal("a discover-mode server in extensions/ was not found")
	}
	if isDiscoverServer(ws, "other") {
		t.Fatal("a server that does not exist was found")
	}
}

// A person types the name of the plugin they installed, not the name of a field in its manifest.
func TestOwnedBy_MatchesTheExtensionName(t *testing.T) {
	for _, tc := range []struct {
		secret, name string
		want         bool
	}{
		{extension.SecretName(extension.Owner("gmail"), "gmail.googleapis.com", "account"), "gmail", true},
		{extension.SecretName(extension.Owner("gmail"), "", "account"), "gmail", true},
		{extension.SecretName(extension.Owner("gmail"), "gmail.googleapis.com", "account"), "gmai", false},
		{extension.SecretName(extension.Owner("other"), "x.example", "account"), "gmail", false},
		{"bare-workspace-secret", "gmail", false},
	} {
		if got := ownedBy(tc.secret, tc.name); got != tc.want {
			t.Errorf("ownedBy(%q, %q) = %v, want %v", tc.secret, tc.name, got, tc.want)
		}
	}
}

// A server that wants a pre-registered OAuth App is told where its manifest is: the server's folder in
// the extensions tree, not the top-level mcp/ folder that tree replaced.
func TestNoRegistrationHelp_NamesTheManifestInTheExtensionsTree(t *testing.T) {
	ws := filepath.Join("data", "workspaces", "main")
	msg := noRegistrationHelp(ws, &mcp.NoDynamicRegistrationError{
		Server: "github", Issuer: "https://github.com", AuthURL: "https://github.com/login/oauth/authorize",
		TokenURL: "https://github.com/login/oauth/access_token",
	}).Error()
	if want := filepath.Join(ws, extension.Dir, "github", mcp.ConfigFile); !strings.Contains(msg, want) {
		t.Errorf("the help does not name %s:\n%s", want, msg)
	}
	if strings.Contains(msg, "mcp/github/mcp.json") {
		t.Errorf("the help names the old place:\n%s", msg)
	}
}
