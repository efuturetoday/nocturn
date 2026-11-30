package serve

import (
	"context"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/efuturetoday/nocturn/internal/auth"
	"github.com/efuturetoday/nocturn/internal/ssh"
	"github.com/efuturetoday/nocturn/internal/ssh/sshtest"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// The app lists the trusted host keys and removes one; every device hears the list without it.
func TestSSHHosts_ListAndForget(t *testing.T) {
	root := t.TempDir()
	reg, err := workspace.NewRegistry(workspace.Host{LLM: fakeLLM{}, Log: slog.New(slog.DiscardHandler)}, root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reg.Close)
	c := connWith(reg)
	c.can = capabilitiesOf(auth.ClassApp)
	c.hub.add(c)
	ws, _ := c.workspace(context.Background(), "main")
	_, k := sshtest.NewKey(t)
	if err := workspace.KnownHostsIn(filepath.Join(root, "main")).Trust(ssh.HostKeyOf("fw.example", k.PublicKey())); err != nil {
		t.Fatal(err)
	}
	if hosts, _ := ws.SSHHosts(); len(hosts) != 1 {
		t.Fatalf("the workspace trusts %+v", hosts)
	}
	drain(c)

	c.run(t, map[string]any{"cmd": "sshhost.list", "ws": "main"})
	list := next[SSHHostList](t, c)
	if list.Ws != "main" || len(list.Items) != 1 || list.Items[0].Host != "fw.example" || list.Items[0].Type != "ssh-ed25519" || list.Items[0].Fingerprint == "" {
		t.Fatalf("list = %+v", list)
	}

	for range 2 { // removing one that is gone is not an error
		c.run(t, map[string]any{"cmd": "sshhost.forget", "ws": "main", "host": "fw.example"})
		if list := next[SSHHostList](t, c); len(list.Items) != 0 {
			t.Fatalf("after forget: %+v", list)
		}
	}
	c.run(t, map[string]any{"cmd": "sshhost.forget", "ws": "main"})
	recvError(t, c, "bad sshhost.forget")

	c.can = capabilitiesOf(auth.ClassAppliance)
	c.run(t, map[string]any{"cmd": "sshhost.list", "ws": "main"})
	recvError(t, c, "")
}
