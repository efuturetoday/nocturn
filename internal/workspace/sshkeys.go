package workspace

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/ssh"
	"github.com/efuturetoday/nocturn/internal/sshgate"
)

// This file is the adapter that lets the secret nodes play ssh.Keys (ADR-35): an SSH key node of a
// mirrored source or of nocturn's own vault, its logins and its material read through the ssh
// package, and its use decided by the tree as any secret's. What an SSH key means is the ssh
// package's; this only puts it on the nodes. sshHostsFile is where ssh_exec keeps the host keys.

var _ ssh.Keys = (*secretNodes)(nil)

// sshHostsFile is the workspace's trusted SSH host keys, beside permissions.json and outside the
// mount: a key in it is one a person approved, and nothing the model can reach writes it.
const sshHostsFile = "ssh-hosts.json"

// sshKey is an SSH key node's use: where it logs in, and how its material is resolved.
type sshKey struct {
	logins ssh.Logins
	key    func(ctx context.Context) (ssh.Key, error)
}

// sshNode is the entry of an SSH key: its destinations the addresses its logins name.
func sshNode(alias, id, from string, logins ssh.Logins, addrs []string, key func(context.Context) (ssh.Key, error)) secretEntry {
	e := secretEntry{
		alias: alias, kind: secret.ItemSSHKey.String(), chat: permtree.Ask,
		node:  permtree.Node{ID: id, From: from},
		ssh:   &sshKey{logins: logins, key: key},
		place: func(context.Context) (secret.Placed, error) { return secret.Placed{}, ssh.ErrNoRequest },
	}
	for _, addr := range addrs {
		if !exactHost(addr) {
			continue
		}
		e.node.Destinations = append(e.node.Destinations, addr)
		if at, err := sshgate.ParseEndpoint(addr); err == nil {
			e.dests = append(e.dests, secret.Destination{Scheme: "ssh", Host: at.Host, Port: at.Port})
		}
	}
	return e
}

// sshItemEntry is the node of a mirrored SSH key: its destinations where its host field (or an
// ssh URI) says it logs in, its material the key and its passphrase field.
func (s *secretNodes) sshItemEntry(source, alias string, it secret.Item) secretEntry {
	logins := ssh.Logins{}
	addrs := logins.AddDestinations(it.Destinations)
	src := func() (secret.Source, error) { return s.source(source) }
	e := sshNode(alias, permtree.GroupSecret+"/"+alias, it.Ref.String(), logins, addrs, ssh.FromSource(src, it))
	e.source = source
	if len(e.node.Destinations) == 0 {
		e.warning = "the SSH key names no host: add a text field \"" + secret.SSHHostField + "\" with user@host to it in " + source
	}
	return e
}

// vaultSSHEntry is the node of an SSH key kept in nocturn's own vault: it logs in as the user the
// owner set at each host they named (`nocturn secret set vault/<name> --ssh-user …`).
func (s *secretNodes) vaultSSHEntry(name string, meta VaultSecret) secretEntry {
	logins := ssh.Logins{}
	var addrs []string
	for _, d := range meta.Destinations {
		if addr, ok := logins.Add(meta.SSHUser, d); ok && !slices.Contains(addrs, addr) {
			addrs = append(addrs, addr)
		}
	}
	vault := s.sec.vault
	key := func(context.Context) (ssh.Key, error) {
		v, ok := vault.Get(name)
		if !ok {
			return ssh.Key{}, fmt.Errorf("vault entry %q: %w", name, secret.ErrNotFound)
		}
		return ssh.Key{PrivateKey: v}, nil
	}
	e := sshNode(aliasVault+"/"+name, vaultNode(name), secret.VaultSourceName+":"+name, logins, addrs, key)
	if len(e.node.Destinations) == 0 {
		e.warning = "no destination: nocturn secret set vault/" + name + " --ssh-user " + meta.SSHUser + " --host <host>"
	}
	return e
}

// sshEntry is the SSH key alias names.
func (s *secretNodes) sshEntry(alias string) (secretEntry, error) {
	e, ok := s.cur.Load().byAlias[alias]
	switch {
	case !ok:
		return secretEntry{}, fmt.Errorf("no secret %q (secret_list names the ones there are)", alias)
	case e.ssh == nil:
		return secretEntry{}, fmt.Errorf("secret %q is a %s, not an SSH key", alias, e.kind)
	}
	return e, nil
}

// Login is the user the SSH key alias logs in as at the endpoint (ssh.Logins.Pick). A secret the
// tree does not offer whoever the call is for is refused here, before anybody is asked about the
// command it would run.
func (s *secretNodes) Login(ctx context.Context, alias string, at sshgate.Endpoint) (string, error) {
	e, err := s.sshEntry(alias)
	if err != nil {
		return "", err
	}
	user, err := e.ssh.logins.Pick(alias, at)
	if err != nil {
		return "", err
	}
	if !s.offered(ctx, e) {
		return "", fmt.Errorf("secret %q is off for this caller (secret_list names the ones it may use)", alias)
	}
	return user, nil
}

// Key asks the permission tree whether the call may use the SSH key alias at address, in the column
// of whoever it is for, and returns how to resolve the key. The answer is remembered as for any
// secret: for a while in the chat's own column, always in the chat column.
func (s *secretNodes) Key(ctx context.Context, alias, address string) (func(context.Context) (ssh.Key, error), error) {
	e, err := s.sshEntry(alias)
	if err != nil {
		return nil, err
	}
	if _, ok := e.ssh.logins[address]; !ok {
		return nil, fmt.Errorf("%s is not a destination of secret %q", address, alias)
	}
	if err := gate.Check(ctx, gate.Action{Kind: secret.UseKind, Target: secretTarget(alias, address)}); err != nil {
		return nil, err
	}
	return e.ssh.key, nil
}

// offered reports whether the tree offers e's node to the holder on ctx, and under an extension's
// code to its column too.
func (s *secretNodes) offered(ctx context.Context, e secretEntry) bool {
	h, ok := permtree.HolderOf(ctx)
	if !ok || s.perms == nil {
		return false
	}
	st := s.perms.cur.Load()
	if st.tree == nil {
		return false
	}
	now := time.Now()
	if ext, ok := permtree.ExtensionOf(ctx); ok && !st.tree.Offers(ext, e.node.ID, now) {
		return false
	}
	return st.tree.Offers(h, e.node.ID, now)
}

// SSHHosts lists the host keys the owner trusted, sorted by host.
func (w *Workspace) SSHHosts() ([]ssh.HostKey, error) { return w.knownHosts.List() }

// ForgetSSHHost removes the key trusted for a host ("fw.example", "fw.example:2222"), reporting
// whether there was one. The next command to the host asks about its key again: this is how a key
// that changed is approved.
func (w *Workspace) ForgetSSHHost(host string) (bool, error) { return w.knownHosts.Forget(host) }

// KnownHostsIn is a workspace folder's trusted host keys, for a command beside the daemon.
func KnownHostsIn(wsDir string) *ssh.KnownHosts {
	return ssh.OpenKnownHosts(filepath.Join(wsDir, sshHostsFile))
}

// SSHLogin is an SSH key node as a surface lists it beside the trusted host keys: where it logs in and
// where it is kept, never its material.
type SSHLogin struct {
	// Alias is its node's name under "secret/": "vault/nas-admin", or a source item's alias.
	Alias string
	// Label is a source item's own name; "" for an entry of nocturn's vault.
	Label string
	// Source is where it is kept: "vault", or the name of the source it is an item of.
	Source string
	// Logins are "user@host:port", one per user the key logs in as at each address, sorted.
	Logins []string
	// Warning is why it cannot be used; "" when it can.
	Warning string
}

// SSHLogins lists the SSH keys of the tree, by alias: what logs in where, for the page that lists the
// hosts.
func (w *Workspace) SSHLogins() []SSHLogin {
	set := w.named.cur.Load()
	var out []SSHLogin
	for _, alias := range sortedKeys(set.byAlias) {
		e := set.byAlias[alias]
		if e.ssh == nil {
			continue
		}
		l := SSHLogin{Alias: alias, Label: e.label, Warning: e.warning}
		if ref, err := secret.ParseRef(e.node.From); err == nil {
			l.Source = ref.Source
		}
		for addr, users := range e.ssh.logins {
			for _, u := range users {
				if u == "" {
					l.Logins = append(l.Logins, addr)
				} else {
					l.Logins = append(l.Logins, u+"@"+addr)
				}
			}
		}
		slices.Sort(l.Logins)
		out = append(out, l)
	}
	return out
}
