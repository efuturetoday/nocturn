package serve

import (
	"context"
	"encoding/json"
	"time"

	"github.com/efuturetoday/nocturn/internal/view"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// The password stores a workspace mirrors into its permission tree (ADR-28), as the owner reviews and
// changes them from a device: the kinds of store there are (secretsource.providers: each provider's
// settings and credentials as forms, which the app draws), which sources are configured and how each
// fares, adding one (or replacing the settings and credentials of one, by its name), editing one
// without its credentials (its name, settings and sync), removing one, and syncing one now. A
// workspace may have several, each under the name the owner gave it. The steps are `nocturn secret
// source`'s (workspace.AddSecretSource and its siblings); the daemon applies them to its running
// state at once.
//
// Every action takes `manage`, the listing too: where the household's passwords live and which
// collection nocturn reads is the owner's to know.
//
// What an add carries is the one thing on this wire nothing else may read (an edit carries none, and
// may go over any connection a device that manages is on): the credentials its provider declares
// (for a Vaultwarden, the account's API key, its email and its master password). They are sent once
// and never sent back; no reply, broadcast, log line or error names them (a failure is scrubbed of
// them before it is said). And an add is refused on a connection that is not private (transport.go):
// the daemon has no TLS, and a password store's master password is not something to send across the
// internet in clear. The listing says whether this connection may add one, so the app can say why
// before anything is typed.

// SecretSourceListCmd requests a workspace's secret sources (client → server).
type SecretSourceListCmd struct {
	Cmd string `json:"cmd" tstype:"'secretsource.list'"`
	Ws  string `json:"ws"`
}

// SecretSourceProvidersCmd requests the kinds of store a source can be (client → server).
type SecretSourceProvidersCmd struct {
	Cmd string `json:"cmd" tstype:"'secretsource.providers'"`
}

// SecretSourceProviders answers secretsource.providers (server → client): each provider with the
// forms a source of it is added with, which the app draws.
type SecretSourceProviders struct {
	Type  string                `json:"type" tstype:"'secretsource.providers'"`
	Items []view.SourceProvider `json:"items"`
}

// SecretSourceAddCmd configures a source under its name (client → server). Without Replace the name
// must be new; with it, it must be a configured source's, whose settings and credentials this
// replaces while its items keep their aliases and rules. SourceType names its provider
// (secretsource.providers), Settings and Credentials are its values of the provider's two forms. The
// credentials are stored in the workspace's vault and never returned.
type SecretSourceAddCmd struct {
	Cmd        string `json:"cmd" tstype:"'secretsource.add'"`
	Ws         string `json:"ws"`
	SourceType string `json:"sourceType"`
	// Name is the owner's name for the source: lower-case letters, digits and '-', at most 32, not
	// "vault" or "ext"; unique in the workspace. The app offers one made of the settings the provider
	// names (nameFrom).
	Name string `json:"name"`
	// Replace says the add replaces the settings and credentials of the source of Name ("Replace
	// credentials" on its page) rather than adding a new one.
	Replace bool `json:"replace,omitempty"`
	// Settings are the values of the provider's settings form; an empty one is left out.
	Settings map[string]string `json:"settings"`
	// Sync is how often it is synced ("5m"); empty is every five minutes, and less than 30 s is 30 s.
	Sync string `json:"sync,omitempty"`
	// Credentials are the values of the provider's credentials form, every one of them.
	Credentials map[string]string `json:"credentials"`
}

// SecretSourceUpdateCmd edits a source without its credentials (client → server): an absent field,
// and a setting it does not name, is left as it is; a setting set to "" clears it. NewName renames
// it, its aliases and the rules on its items with it. A setting the provider pins to the credentials
// (a Vaultwarden's server) is refused when it differs: a new one is a replacing add.
type SecretSourceUpdateCmd struct {
	Cmd      string            `json:"cmd" tstype:"'secretsource.update'"`
	Ws       string            `json:"ws"`
	Name     string            `json:"name"`
	NewName  *string           `json:"newName,omitempty"`
	Settings map[string]string `json:"settings,omitempty"`
	Sync     *string           `json:"sync,omitempty"`
}

// SecretSourceRemoveCmd forgets a source, its credentials and every rule on its items (client →
// server).
type SecretSourceRemoveCmd struct {
	Cmd  string `json:"cmd" tstype:"'secretsource.remove'"`
	Ws   string `json:"ws"`
	Name string `json:"name"`
}

// SecretSourceSyncCmd unlocks a source if it is locked and syncs it now (client → server).
type SecretSourceSyncCmd struct {
	Cmd  string `json:"cmd" tstype:"'secretsource.sync'"`
	Ws   string `json:"ws"`
	Name string `json:"name"`
}

// SecretSourceList answers secretsource.list, and is sent to every device that may manage after a
// source changed or a sync it asked for ended (server → client).
type SecretSourceList struct {
	Type  string              `json:"type" tstype:"'secretsource.list'"`
	Ws    string              `json:"ws"`
	Items []view.SecretSource `json:"items"`
	// Private says the connection it is sent on may carry credentials: TLS, the machine the daemon runs
	// on, or a peer on the home network. Over any other, secretsource.add is refused.
	Private bool `json:"private"`
}

// sourceSyncTimeout bounds a sync a device asked for, which runs past the command that asked.
const sourceSyncTimeout = 2 * time.Minute

// notPrivate is what an add over a connection that is not private is refused with.
const notPrivate = "refused: this connection is neither encrypted nor from the home network, so the source's " +
	"credentials would cross the internet in clear. Add the source from the home network, on the machine " +
	"nocturn runs on (nocturn secret source add <type> --name …), or reach nocturn over TLS"

// secretSourceCmd dispatches a secretsource.* action.
func (c *conn) secretSourceCmd(ctx context.Context, cmd string, data []byte) {
	if !c.can.manage {
		c.badRequest(ctx, "this device may not manage the secret sources")
		return
	}
	switch cmd {
	case "secretsource.providers":
		c.send(ctx, SecretSourceProviders{Type: "secretsource.providers", Items: view.SourceProviders()})

	case "secretsource.list":
		var m SecretSourceListCmd
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad secretsource.list")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		list, err := secretSourceList(ws)
		if err != nil {
			c.log.Error("secret sources cannot be read", "ws", ws.Name(), "err", err)
			c.badRequest(ctx, "secretsource.list: the secret sources cannot be read: "+err.Error())
			return
		}
		list.Private = c.private
		c.send(ctx, list)

	case "secretsource.add":
		// Before the payload is even read: a reply cannot unsend what crossed the network, but it
		// must not look as if this had worked.
		if !c.private {
			c.log.Warn("secret source add refused: the connection is not private")
			c.badRequest(ctx, "secretsource.add: "+notPrivate)
			return
		}
		var m SecretSourceAddCmd
		if err := json.Unmarshal(data, &m); err != nil {
			// The decoder's error may quote what it could not read.
			c.badRequest(ctx, "bad secretsource.add")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		src := workspace.SecretSource{Name: m.Name, Type: m.SourceType, Settings: m.Settings, Sync: m.Sync}
		creds := workspace.SourceCredentials(m.Credentials)
		change := workspace.AddSource
		if m.Replace {
			change = workspace.ReplaceSource
		}
		if err := ws.AddSecretSource(src, creds, change); err != nil {
			why := creds.Redact(err.Error())
			c.log.Warn("could not add a secret source", "ws", ws.Name(), "source", src.Name, "err", why)
			c.badRequest(ctx, "secretsource.add: "+why)
			return
		}
		c.log.Info("secret source added", "ws", ws.Name(), "source", src.Name, "type", src.Type, "replaced", m.Replace)
		c.broadcastSecretSources(ws)
		c.syncSourceLater(ctx, ws, src.Name)

	case "secretsource.update":
		var m SecretSourceUpdateCmd
		if err := json.Unmarshal(data, &m); err != nil || m.Name == "" {
			c.badRequest(ctx, "bad secretsource.update")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		edit := workspace.SourceEdit{Name: m.NewName, Settings: m.Settings, Sync: m.Sync}
		// Not on this goroutine: the edit waits for a sync that may be talking to the server.
		go func() {
			now, err := ws.UpdateSecretSource(m.Name, edit)
			if err != nil {
				c.log.Warn("could not edit a secret source", "ws", ws.Name(), "source", m.Name, "err", err)
				c.send(ctx, newError("secretsource.update: "+err.Error()))
				if now == "" {
					return
				}
			} else {
				c.log.Info("secret source edited", "ws", ws.Name(), "source", m.Name, "now", now)
			}
			c.broadcastSecretSources(ws)
			c.syncSourceLater(ctx, ws, now)
		}()

	case "secretsource.remove":
		var m SecretSourceRemoveCmd
		if err := json.Unmarshal(data, &m); err != nil || m.Name == "" {
			c.badRequest(ctx, "bad secretsource.remove")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		// Not on this goroutine: removing waits for a sync that may be talking to the server.
		go func() {
			if err := ws.RemoveSecretSource(m.Name); err != nil {
				c.log.Error("could not remove a secret source", "ws", ws.Name(), "source", m.Name, "err", err)
				c.send(ctx, newError("secretsource.remove: could not remove it: "+err.Error()))
				return
			}
			c.log.Info("secret source removed", "ws", ws.Name(), "source", m.Name)
			c.broadcastSecretSources(ws)
		}()

	case "secretsource.sync":
		var m SecretSourceSyncCmd
		if err := json.Unmarshal(data, &m); err != nil || m.Name == "" {
			c.badRequest(ctx, "bad secretsource.sync")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		c.syncSourceLater(ctx, ws, m.Name)

	default:
		c.badRequest(ctx, "unknown action: "+cmd)
	}
}

// syncSourceLater syncs a source past the command that asked, and tells every device that may manage
// how it fared. A sync talks to the server and may take its time; the connection's reader must not
// wait for it.
func (c *conn) syncSourceLater(ctx context.Context, ws secretSources, name string) {
	go func() {
		work, cancel := context.WithTimeout(context.WithoutCancel(ctx), sourceSyncTimeout)
		defer cancel()
		if err := ws.SyncSecretSource(work, name); err != nil {
			c.send(ctx, newError("secretsource.sync: "+err.Error()))
			return
		}
		c.broadcastSecretSources(ws)
	}()
}

// broadcastSecretSources sends a workspace's sources to every connection that may manage, each told
// whether it may add one.
func (c *conn) broadcastSecretSources(ws secretSources) {
	list, err := secretSourceList(ws)
	if err != nil {
		c.log.Error("secret sources cannot be read", "ws", ws.Name(), "err", err)
		return
	}
	for _, private := range []bool{false, true} {
		list.Private = private
		c.hub.broadcastTo(func(o *conn) bool { return o.can.manage && o.private == private }, list)
	}
}

func secretSourceList(ws secretSources) (SecretSourceList, error) {
	reports, err := ws.SecretSources()
	if err != nil {
		return SecretSourceList{}, err
	}
	return SecretSourceList{Type: "secretsource.list", Ws: ws.Name(), Items: view.SecretSources(reports)}, nil
}
