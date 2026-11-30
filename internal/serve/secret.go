package serve

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/efuturetoday/nocturn/internal/view"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// Giving a consumer its credential from a device (ADR-28): one way for every consumer, an MCP server
// and a plugin's or a skill's declared credential alike. The device lists the secrets there are
// (secret.list: aliases, types and destination hosts, never values), and either binds one to the
// consumer (secret.bind), or makes a new entry of nocturn's own vault for the consumer's host and
// binds that (secret.create). The steps are the workspace's (Workspace.BindCredential, the
// CreateVaultSecret that `nocturn secret set vault/<name>` shares); the consumer holds the reference,
// and the tree decides its use.
//
// Every action takes `manage`, the listing too: which secrets the household keeps is the owner's to
// know. A bind carries no value and works over any connection. A create carries one, the only thing
// on this wire nothing else may read: it is refused on a connection that is not private (transport.go,
// the rule secretsource.add follows), sent once and never sent back, and no reply, broadcast, log line
// or error names it.

// SecretListCmd requests the secrets a consumer can be given (client → server).
type SecretListCmd struct {
	Cmd string `json:"cmd" tstype:"'secret.list'"`
	Ws  string `json:"ws"`
}

// SecretBindCmd gives a consumer the secret of an alias (client → server). Consumer is
// "<extension>[/<credential>]": an MCP server by its name, a plugin's or a skill's credential by the
// extension's and, when it declares more than one, the credential's. The secret's destinations must
// include the consumer's host.
type SecretBindCmd struct {
	Cmd      string `json:"cmd" tstype:"'secret.bind'"`
	Ws       string `json:"ws"`
	Consumer string `json:"consumer"`
	Alias    string `json:"alias"`
}

// SecretCreateCmd puts a new entry into nocturn's own vault, the secret vault/<name>, which may be sent
// to the hosts named, and, with Bind, gives it to that consumer (client → server). Refused on a
// connection that is not private.
type SecretCreateCmd struct {
	Cmd   string   `json:"cmd" tstype:"'secret.create'"`
	Ws    string   `json:"ws"`
	Name  string   `json:"name"`
	Value string   `json:"value"`
	Hosts []string `json:"hosts"`
	// SSHUser makes the secret an SSH key: Value is its private key (unencrypted, OpenSSH or PEM), and
	// it logs in as this user at each of Hosts (host or host:port), used by ssh_exec and never in a
	// request. Such a key is given to no consumer: Bind must be empty.
	SSHUser string `json:"sshUser,omitempty"`
	// Bind is a consumer to give the new secret to, as secret.bind names one; empty gives it to none.
	Bind string `json:"bind,omitempty"`
}

// SecretList answers secret.list, and is sent to every device that may manage after a secret was
// made (server → client).
type SecretList struct {
	Type  string              `json:"type" tstype:"'secret.list'"`
	Ws    string              `json:"ws"`
	Items []view.SecretChoice `json:"items"`
	// Private says the connection it is sent on may carry a secret's value: TLS, or the machine the
	// daemon runs on. Over any other, secret.create is refused.
	Private bool `json:"private"`
}

// SecretBound says a consumer was given a secret, to the device that asked (server → client). The
// consumer's own list (mcp.list, plugin.settings) follows once the workspace has reloaded.
type SecretBound struct {
	Type     string `json:"type" tstype:"'secret.bound'"`
	Ws       string `json:"ws"`
	Consumer string `json:"consumer"`
	Alias    string `json:"alias"`
}

// SecretCreated says a secret was made, to the device that asked (server → client).
type SecretCreated struct {
	Type  string `json:"type" tstype:"'secret.created'"`
	Ws    string `json:"ws"`
	Alias string `json:"alias"`
}

// notPrivateValue is what a create over a connection that is not private is refused with.
const notPrivateValue = "refused: this connection is neither encrypted nor from the home network, so the secret's value " +
	"would cross the internet in clear. Choose one of your secrets instead, type it from the home network or on the " +
	"machine nocturn runs on (nocturn secret set vault/<name> --host <host>), or reach nocturn over TLS"

// secretCmd dispatches a secret.* action.
func (c *conn) secretCmd(ctx context.Context, cmd string, data []byte) {
	if !c.can.manage {
		c.badRequest(ctx, "this device may not manage the household's secrets")
		return
	}
	switch cmd {
	case "secret.list":
		var m SecretListCmd
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad secret.list")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		list := secretList(ws)
		list.Private = c.private
		c.send(ctx, list)

	case "secret.bind":
		var m SecretBindCmd
		if err := json.Unmarshal(data, &m); err != nil || m.Consumer == "" || m.Alias == "" {
			c.badRequest(ctx, "bad secret.bind")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		if err := ws.BindCredential(m.Consumer, m.Alias); err != nil {
			c.badRequest(ctx, "secret.bind: "+err.Error())
			return
		}
		c.log.Info("a consumer was given a secret", "ws", ws.Name(), "consumer", m.Consumer, "secret", m.Alias)
		c.send(ctx, SecretBound{Type: "secret.bound", Ws: ws.Name(), Consumer: m.Consumer, Alias: m.Alias})
		c.applyCredential(ws, m.Consumer)

	case "secret.create":
		// Before the payload is even read: a reply cannot unsend what crossed the network, but it must
		// not look as if this had worked.
		if !c.private {
			c.log.Warn("secret create refused: the connection is not private")
			c.badRequest(ctx, "secret.create: "+notPrivateValue)
			return
		}
		var m SecretCreateCmd
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad secret.create") // never the decoder's text: it may quote the value
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		if m.SSHUser != "" && m.Bind != "" {
			c.badRequest(ctx, "secret.create: an SSH key is given to no consumer")
			return
		}
		value := []byte(strings.TrimRight(m.Value, "\r\n"))
		if m.SSHUser != "" {
			value = append(value, '\n') // a PEM block ends with its line
		}
		err := ws.CreateVaultSecret(m.Name, value, workspace.VaultSecret{Destinations: m.Hosts, SSHUser: m.SSHUser})
		clear(value)
		if err != nil {
			c.badRequest(ctx, "secret.create: "+err.Error())
			return
		}
		alias := "vault/" + m.Name
		c.log.Info("a secret was made", "ws", ws.Name(), "secret", alias, "hosts", m.Hosts, "ssh_user", m.SSHUser)
		c.send(ctx, SecretCreated{Type: "secret.created", Ws: ws.Name(), Alias: alias})
		c.broadcastSecrets(ws)
		if m.Bind == "" {
			return
		}
		if err := ws.BindCredential(m.Bind, alias); err != nil {
			c.badRequest(ctx, "secret.bind: "+err.Error())
			return
		}
		c.log.Info("a consumer was given a secret", "ws", ws.Name(), "consumer", m.Bind, "secret", alias)
		c.send(ctx, SecretBound{Type: "secret.bound", Ws: ws.Name(), Consumer: m.Bind, Alias: alias})
		c.applyCredential(ws, m.Bind)

	default:
		c.badRequest(ctx, "unknown action: "+cmd)
	}
}

// applyCredential reloads the workspace after a consumer was given its credential, past the command
// that asked (a reload runs every server's handshake), then tells every device how the servers and
// the plugins stand, and the consumer's settings when it is a plugin.
func (c *conn) applyCredential(ws space, consumer string) {
	log := c.log.With("ws", ws.Name(), "consumer", consumer)
	go func() {
		if err := ws.Reload(); err != nil {
			log.Error("reloading the workspace after a credential changed", "err", err)
			return
		}
		c.hub.broadcast(mcpList(ws))
		c.hub.broadcast(pluginList(ws))
		name, _, _ := strings.Cut(consumer, "/")
		if s, err := ws.PluginSettings(name); err == nil {
			c.hub.broadcast(pluginSettingsInfo(ws.Name(), s))
		}
	}()
}

// broadcastSecrets sends the secrets to every connection that may manage, each told whether it may
// make one.
func (c *conn) broadcastSecrets(ws secretBinding) {
	list := secretList(ws)
	for _, private := range []bool{false, true} {
		list.Private = private
		c.hub.broadcastTo(func(o *conn) bool { return o.can.manage && o.private == private }, list)
	}
}

func secretList(ws secretBinding) SecretList {
	return SecretList{Type: "secret.list", Ws: ws.Name(), Items: view.SecretChoices(ws.SecretChoices())}
}
