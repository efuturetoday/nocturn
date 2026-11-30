package serve

import (
	"context"
	"encoding/json"

	"github.com/efuturetoday/nocturn/internal/view"
)

// The SSH host keys a workspace trusts (ADR-35), the SSH keys it logs in with, and a way to take a host
// key back. A new SSH key is made with secret.create (its sshUser), on a private connection only.
//
// A key in the list is one a person approved the first time a command went to its host; ssh_exec runs
// there only while the host presents exactly that key, and refuses a changed one. Removing a key is
// how a new one is approved: the next command asks about it. Both actions take `manage`, as the
// permissions do: the list says which servers the assistant reaches, and removing an entry changes
// what it will trust.

// SSHHostListCmd requests a workspace's trusted host keys (client → server).
type SSHHostListCmd struct {
	Cmd string `json:"cmd" tstype:"'sshhost.list'"`
	Ws  string `json:"ws"`
}

// SSHHostForgetCmd removes the key trusted for one host (client → server).
type SSHHostForgetCmd struct {
	Cmd  string `json:"cmd" tstype:"'sshhost.forget'"`
	Ws   string `json:"ws"`
	Host string `json:"host"`
}

// SSHHostList answers sshhost.list, and is broadcast after a removal (server → client).
type SSHHostList struct {
	Type  string         `json:"type" tstype:"'sshhost.list'"`
	Ws    string         `json:"ws"`
	Items []view.SSHHost `json:"items"`
	// Keys are the SSH keys the assistant may log in with, and where: a host is reached with one of
	// them, and trusted by its entry in Items.
	Keys []view.SSHKey `json:"keys"`
}

// sshHostCmd dispatches an sshhost.* action.
func (c *conn) sshHostCmd(ctx context.Context, cmd string, data []byte) {
	if !c.can.manage {
		c.badRequest(ctx, "this device may not review the trusted host keys")
		return
	}
	switch cmd {
	case "sshhost.list":
		var m SSHHostListCmd
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad sshhost.list")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		list, err := sshHostList(ws)
		if err != nil {
			c.log.Error("trusted host keys cannot be read", "ws", ws.Name(), "err", err)
			c.badRequest(ctx, "the trusted host keys cannot be read: "+err.Error())
			return
		}
		c.send(ctx, list)

	case "sshhost.forget":
		var m SSHHostForgetCmd
		if err := json.Unmarshal(data, &m); err != nil || m.Host == "" {
			c.badRequest(ctx, "bad sshhost.forget")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		had, err := ws.ForgetSSHHost(m.Host)
		if err != nil {
			c.log.Error("could not remove a trusted host key", "ws", ws.Name(), "host", m.Host, "err", err)
			c.badRequest(ctx, "could not remove it: "+err.Error())
			return
		}
		if had {
			c.log.Info("removed a trusted host key", "ws", ws.Name(), "host", m.Host)
		}
		list, err := sshHostList(ws)
		if err != nil {
			c.badRequest(ctx, "the trusted host keys cannot be read: "+err.Error())
			return
		}
		// To everyone: a second device still listing the key would offer to remove nothing.
		c.hub.broadcast(list)

	default:
		c.badRequest(ctx, "unknown action: "+cmd)
	}
}

func sshHostList(ws trustedHosts) (SSHHostList, error) {
	keys, err := ws.SSHHosts()
	if err != nil {
		return SSHHostList{}, err
	}
	return SSHHostList{Type: "sshhost.list", Ws: ws.Name(), Items: view.SSHHosts(keys), Keys: view.SSHKeys(ws.SSHLogins())}, nil
}
