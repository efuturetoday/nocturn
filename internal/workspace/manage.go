package workspace

import (
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"

	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/mcp"
	"github.com/efuturetoday/nocturn/internal/plugin"
	"github.com/efuturetoday/nocturn/internal/secret/oauth"
	"github.com/efuturetoday/nocturn/internal/skill"
)

// Extensions is how a workspace's contents change, and what they are on disk: installing a package,
// declaring or removing an MCP server, removing a plugin or a skill, switching a skill on or off,
// listing and reading skills. Every surface (the WebSocket server, the terminal, the CLI) calls these,
// so what a removal revokes is decided once.
//
// None of them reloads. A change takes effect on the next Workspace.Reload, which re-runs discovery —
// MCP handshakes included, seconds each — so a surface decides when to run it and what to tell its
// clients meanwhile. The disk is the truth either way: it is what the next start will see.
type Extensions struct {
	// dir is the one tree installed things live in, whatever they carry (extension.Dir).
	dir string
	// perms is where a removal drops what was stored for the removed thing.
	perms *Permissions
	// named is the secret nodes, for a server that names one.
	named *secretNodes
	log   *slog.Logger
}

// Dir is the one tree installed things live in. Skills, plugins and MCP servers all live in it,
// because an extension is one thing whatever it carries.
func (e *Extensions) Dir() string { return e.dir }

// Extensions is what the workspace is made of, to list and to change.
func (w *Workspace) Extensions() *Extensions { return w.ext }

// Install writes a package into its own folder of the extensions tree. A folder that exists is not
// overwritten (extension.Install).
func (e *Extensions) Install(p extension.Package) error {
	if err := extension.Install(e.dir, p); err != nil {
		return err
	}
	e.log.Info("installed an extension", "extension", p.Name)
	return nil
}

// AddMCPServer declares a remote MCP server. Its handshake runs on the next Reload.
//
// A server that names a secret is refused unless the secret may go to the server's host: it could not
// connect with it anywhere else (ADR-28). An OAuth client's secret is not written into mcp.json: it
// goes into the server's own shard, as the client a sign-in keeps beside its token (oauth.Record),
// which every sign-in and refresh prefers over the declaration (oauth.ChooseClient). A locked vault
// refuses it rather than write it in clear.
func (e *Extensions) AddMCPServer(srv mcp.Server) error {
	if srv.Secret != "" && e.named != nil {
		if _, _, err := e.named.chooseFor(srv.Secret, srv.URL); err != nil {
			return err
		}
	}
	var client *oauth.Record
	if o := srv.OAuth; o != nil && o.ClientSecret != "" {
		if e.named == nil || e.named.sec.master == nil {
			return errors.New("the vault is locked: an OAuth client secret is kept in the vault, never in mcp.json")
		}
		client = &oauth.Record{AuthURL: o.AuthURL, TokenURL: o.TokenURL, ClientID: o.ClientID, ClientSecret: o.ClientSecret, Scopes: o.Scopes}
		bare := *o
		bare.ClientSecret = ""
		srv.OAuth = &bare
	}
	if err := mcp.Write(e.dir, srv); err != nil {
		return err
	}
	if client != nil {
		host, _ := mcp.Host(srv.URL)
		tokens := extension.NewShardTokens(e.named.sec.master, e.named.dir, e.named.name, e.log)
		if err := oauth.StoreRecord(tokens, mcp.SecretName(srv.Name, host), *client); err != nil {
			// A declaration whose client cannot sign in is a server that looks configured and is not.
			_ = mcp.Remove(e.dir, srv.Name)
			return fmt.Errorf("store the OAuth client of %s: %w", srv.Name, err)
		}
	}
	return e.grantConnectionSecret(srv)
}

// RemoveMCPServer removes a server's declaration, the rules stored for its tools and the remembered
// network answers of its host.
//
// The host is read BEFORE the folder goes, because the folder is the only place its URL is written
// down — and from the declaration, not from the live snapshot: a server added moments ago is on disk
// while the reload that would publish it may still run, and reading the snapshot would skip the
// revocation for exactly the server most likely to be removed again right away.
func (e *Extensions) RemoveMCPServer(name string) error {
	var hosts []string
	if s, err := mcp.Read(e.dir, name); err == nil {
		if host, ok := mcp.Host(s.URL); ok && host != "" {
			hosts = append(hosts, host)
		}
	} else {
		e.log.Warn("could not read an MCP server's declaration before removing it", "server", name, "err", err)
	}
	if err := mcp.Remove(e.dir, name); err != nil {
		return err
	}
	e.forget("mcp server", name, hosts)
	return nil
}

// RemovePlugin removes a plugin, its token (the secret shard lives in its folder), the rules stored
// for it and the remembered network answers of the hosts its manifest declares credentials for. The hosts are read from the
// manifest on disk before the folder goes, for the reason RemoveMCPServer gives.
func (e *Extensions) RemovePlugin(name string) error {
	var hosts []string
	if loaded, err := plugin.Load(filepath.Join(e.dir, name)); err == nil {
		for _, cred := range loaded.Manifest.Credentials {
			hosts = append(hosts, cred.Host)
		}
	} else {
		e.log.Warn("could not read a plugin's manifest before removing it", "plugin", name, "err", err)
	}
	if err := plugin.Remove(e.dir, name); err != nil {
		return err
	}
	e.forget("plugin", name, hosts)
	return nil
}

// RemoveSkill removes a skill and the remembered network answers of the hosts its folder declares
// credentials for. A skill that declares a credential has the shape a plugin has, so it is treated
// the same. The folder is what owns the credential, and the name is what the model calls it, so the
// folder is looked up first.
func (e *Extensions) RemoveSkill(name string) error {
	var hosts []string
	if folder, ok := skill.FolderOf(e.dir, name); ok {
		hosts = CredentialHosts(e.dir, folder)
	}
	if err := skill.Remove(e.dir, name); err != nil {
		return err
	}
	e.forget("skill", name, hosts)
	return nil
}

// SetSkillEnabled switches a skill on or off.
func (e *Extensions) SetSkillEnabled(name string, on bool) error {
	return skill.SetEnabled(e.dir, name, on)
}

// SkillBody returns a skill's SKILL.md.
func (e *Extensions) SkillBody(name string) (string, error) {
	return skill.Read(e.dir, name)
}

// Skills lists the installed skills as they are on disk, disabled ones included.
func (e *Extensions) Skills() ([]skill.Entry, error) {
	return skill.List(e.dir)
}

// forget drops what was stored for a removed thing (Permissions.forgetExtension): the rules on its
// nodes, its own code's column, and a chat's remembered network answer for each host it reached.
// Rules on nodes that are gone would decide again the day a node of that name came back, for
// something nobody answered them for.
func (e *Extensions) forget(what, name string, hosts []string) {
	n, err := e.perms.forgetExtension(name, hosts)
	if err != nil {
		e.log.Error("could not drop the permissions of a removed "+what, "name", name, "err", err)
		return
	}
	if n > 0 {
		e.log.Info("dropped the permissions of a removed "+what, "name", name, "rules", n, "hosts", hosts)
	}
}
