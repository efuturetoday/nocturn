package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/hitl"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/ssh"
	"github.com/efuturetoday/nocturn/internal/ssh/sshtest"
	"github.com/efuturetoday/nocturn/internal/sshgate"
)

// recorder approves every ask once and keeps what it was asked.
type recorder struct {
	mu   sync.Mutex
	acts []gate.Action
	deny map[string]bool // by Kind
}

func (r *recorder) Ask(_ context.Context, a gate.Action, _ gate.Recall, _ []gate.Grant) (bool, gate.Grant, gate.Recall, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.acts = append(r.acts, a)
	return !r.deny[a.Kind], gate.Grant{Kind: a.Kind, Target: a.Target}, gate.RecallNever, nil
}

func (r *recorder) kinds() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, a := range r.acts {
		out = append(out, a.Kind)
	}
	return out
}

func (r *recorder) reset() {
	r.mu.Lock()
	r.acts = nil
	r.mu.Unlock()
}

// sshWorkspace is a workspace whose Bitwarden collection holds one SSH key that logs in as admin at
// a test server, its passphrase in the item.
func sshWorkspace(t *testing.T, appr gate.Approver) (*Workspace, *sshtest.Server, string) {
	t.Helper()
	priv, signer := sshtest.NewKey(t)
	srv := sshtest.Start(t, "admin", signer.PublicKey())
	addr := "127.0.0.1:" + srv.Port()
	ref := secret.Ref{Source: "bitwarden", Item: "ssh-1"}
	coll := &fakeCollection{material: map[string]secret.Material{
		ref.String(): secret.SSHKey{PrivateKey: sshtest.PEM(t, priv, "a long passphrase")},
		ref.String() + "/" + secret.SSHPassphraseField: secret.Token{Value: []byte("a long passphrase")},
	}}
	coll.set(secret.Item{Ref: ref, Name: "Firewall admin", Type: secret.ItemSSHKey,
		Fields:       []string{secret.SSHHostField, secret.SSHPassphraseField},
		Destinations: []secret.Destination{{Scheme: "ssh", User: "admin", Host: "127.0.0.1", Port: srv.Port()}}})
	w, _ := secretWorkspace(t, coll, appr)
	return w, srv, addr
}

func sshArgs(addr, command string) string {
	raw, _ := json.Marshal(map[string]string{"host": addr, "command": command, "as": "firewall-admin"})
	return string(raw)
}

// The SSH key is a secret node with its host as destination; a chat is asked about the command, the
// host key the first time, and the key; the server runs exactly the words written.
func TestSSH_RunsInAChatAfterItsAsks(t *testing.T) {
	appr := &recorder{}
	w, srv, addr := sshWorkspace(t, appr)
	tree := w.perms.cur.Load().tree
	n, ok := tree.Node("secret/firewall-admin")
	if !ok || !slices.Equal(n.Destinations, []string{addr}) {
		t.Fatalf("secret node = %+v, %v", n, ok)
	}
	if list, _ := callAs(w, permtree.InChat("c1"), appr, toolSecretList, `{}`); !strings.Contains(list, `"type":"ssh-key"`) {
		t.Fatalf("secret_list: %s", list)
	}

	out, err := callAs(w, permtree.InChat("c1"), appr, ssh.ExecTool, sshArgs(addr, "echo 'hello world' ';' id"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"stdout":"hello world ; id\n"`) {
		t.Errorf("result %s", out)
	}
	if ran := srv.Ran(); len(ran) != 1 || !slices.Equal(ran[0], sshgate.Argv{"echo", "hello world", ";", "id"}) {
		t.Errorf("the server ran %q", ran)
	}
	if got := appr.kinds(); !slices.Equal(got, []string{sshgate.Kind, sshgate.HostKeyKind, secret.UseKind}) {
		t.Errorf("asked %v", got)
	}
	if hosts, _ := w.SSHHosts(); len(hosts) != 1 || hosts[0].Host != addr || hosts[0].By != "chat:c1" {
		t.Errorf("trusted %+v", hosts)
	}
	if strings.Contains(out, "a long passphrase") {
		t.Error("the passphrase reached the model")
	}

	// The owner allows echo on the host and the key for every chat: nothing is asked any more, and
	// what the rule does not name still asks.
	for _, r := range []permtree.Rule{
		{Node: "builtin/ssh_exec", Target: addr + " echo *", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.SourceOwner},
		{Node: "secret/firewall-admin", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.SourceOwner},
	} {
		if err := w.perms.set(r); err != nil {
			t.Fatal(err)
		}
	}
	appr.reset()
	if _, err := callAs(w, permtree.InChat("c1"), appr, ssh.ExecTool, sshArgs(addr, "echo again")); err != nil {
		t.Fatal(err)
	}
	if got := appr.kinds(); len(got) != 0 {
		t.Errorf("asked %v under the owner's rules", got)
	}
	if _, err := callAs(w, permtree.InChat("c1"), appr, ssh.ExecTool, sshArgs(addr, "fail")); err != nil {
		t.Fatal(err)
	}
	if got := appr.kinds(); !slices.Equal(got, []string{sshgate.Kind}) {
		t.Errorf("asked %v for a command no rule names", got)
	}
}

// A changed host key is refused and the key never resolved; once the owner forgets the old key, the
// new one is asked about.
func TestSSH_ChangedHostKey(t *testing.T) {
	appr := &recorder{}
	w, srv, addr := sshWorkspace(t, appr)
	if _, err := callAs(w, permtree.InChat("c1"), appr, ssh.ExecTool, sshArgs(addr, "echo hi")); err != nil {
		t.Fatal(err)
	}
	srv.Rekey(t)
	appr.reset()
	_, err := callAs(w, permtree.InChat("c1"), appr, ssh.ExecTool, sshArgs(addr, "echo hi"))
	if !errors.Is(err, ssh.ErrHostKeyChanged) {
		t.Fatalf("err = %v", err)
	}
	if slices.Contains(appr.kinds(), sshgate.HostKeyKind) {
		t.Error("asked to trust a changed key")
	}
	if had, err := w.ForgetSSHHost(addr); !had || err != nil {
		t.Fatalf("ForgetSSHHost = %v, %v", had, err)
	}
	appr.reset()
	if _, err := callAs(w, permtree.InChat("c1"), appr, ssh.ExecTool, sshArgs(addr, "echo hi")); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(appr.kinds(), sshgate.HostKeyKind) {
		t.Error("the new key was not asked about")
	}
}

// Voice, an agent and a remote device have no ssh tool by default; a declined host key keeps the
// host untrusted; the SSH key rides no request; an alias that is no SSH key cannot log in.
func TestSSH_WhoMayNot(t *testing.T) {
	appr := &recorder{deny: map[string]bool{sshgate.HostKeyKind: true}}
	w, srv, addr := sshWorkspace(t, appr)
	for _, h := range []permtree.Holder{permtree.Voice, permtree.Agent("backup"), permtree.Remote("laptop")} {
		if _, err := callAs(w, h, appr, ssh.ExecTool, sshArgs(addr, "echo hi")); err == nil {
			t.Errorf("%s ran a command", h)
		}
	}
	if _, err := callAs(w, permtree.InChat("c1"), appr, ssh.ExecTool, sshArgs(addr, "echo hi")); !errors.Is(err, gate.ErrDenied) {
		t.Errorf("a declined host key: %v", err)
	}
	if hosts, _ := w.SSHHosts(); len(hosts) != 0 || len(srv.Ran()) != 0 {
		t.Errorf("trusted %+v, ran %q", hosts, srv.Ran())
	}
	if err := w.perms.set(permtree.Rule{Node: "builtin/http_read", Target: "*", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.SourceOwner}); err != nil {
		t.Fatal(err)
	}
	_, err := callAs(w, permtree.InChat("c1"), appr, "http_read", `{"url":"http://`+addr+`/","as":"firewall-admin"}`)
	if err == nil || !strings.Contains(err.Error(), "SSH key") {
		t.Errorf("http_read as an SSH key: %v", err)
	}
	if _, err := callAs(w, permtree.InChat("c1"), appr, ssh.ExecTool, sshArgs("other.example", "echo hi")); err == nil || !strings.Contains(err.Error(), "not a destination") {
		t.Errorf("another host: %v", err)
	}

	// A key that is off for the caller is refused before anybody is asked about the command.
	if err := w.perms.set(permtree.Rule{Node: "secret/firewall-admin", Holder: permtree.Chat, Cell: permtree.Off, Source: permtree.SourceOwner}); err != nil {
		t.Fatal(err)
	}
	appr.reset()
	if _, err := callAs(w, permtree.InChat("c1"), appr, ssh.ExecTool, sshArgs(addr, "echo hi")); err == nil || !strings.Contains(err.Error(), "off for this caller") {
		t.Errorf("an Off key: %v", err)
	}
	if got := appr.kinds(); len(got) != 0 {
		t.Errorf("asked %v about a command whose key is off", got)
	}
}

// The policy: ssh_exec is a tool with the ssh target type, asked in a chat on "*" by default; a host
// key is asked of a chat and never remembered, and of nobody who has no ssh tool.
func TestSSH_Policy(t *testing.T) {
	appr := &recorder{}
	w, _, _ := sshWorkspace(t, appr)
	st := w.perms.cur.Load()
	tn := st.tools[ssh.ExecTool]
	if tn.target != permtree.SSH || tn.kind != sshgate.Kind {
		t.Fatalf("ssh_exec node = %+v", tn)
	}
	target := "admin@fw.example docker ps"
	if c := st.tree.Decide(permtree.InChat("c1"), tn.id, []string{target}, t0()); c != permtree.Ask {
		t.Errorf("chat %s", c)
	}
	for _, h := range []permtree.Holder{permtree.Voice, permtree.Agent("backup"), permtree.Remote("x")} {
		if st.tree.Offers(h, tn.id, t0()) {
			t.Errorf("%s is offered ssh_exec", h)
		}
	}
	hostKey := gate.Action{Tool: ssh.ExecTool, Kind: sshgate.HostKeyKind, Target: "fw.example ssh-ed25519 SHA256:x"}
	ctx := permtree.WithHolder(context.Background(), permtree.InChat("c1"))
	if r := w.perms.Decide(ctx, hostKey); !reflect.DeepEqual(r, gate.AskWith(gate.RecallNever)) {
		t.Errorf("host key in a chat: %+v", r)
	}
	if r := w.perms.Decide(permtree.WithHolder(context.Background(), permtree.Voice), hostKey); !reflect.DeepEqual(r, gate.Denied()) {
		t.Errorf("host key by voice: %+v", r)
	}
	other := hostKey
	other.Tool = "http_read"
	if r := w.perms.Decide(ctx, other); !reflect.DeepEqual(r, gate.Denied()) {
		t.Errorf("host key from another tool: %+v", r)
	}
	// The command's ask names the key it would log in with, as the inbox keeps it.
	a := &asked{next: &recorder{}, ws: "test", perms: w.perms, told: w.told}
	_, _, _, _ = a.Ask(secret.WithNamed(ctx, "firewall-admin"), gate.Action{Tool: ssh.ExecTool, Kind: sshgate.Kind, Target: target}, gate.RecallAlways, nil)
	kept := w.told.List(hitl.RecordKind)
	if len(kept) == 0 {
		t.Fatal("the ask was not kept")
	}
	var rec hitl.Record
	if err := json.Unmarshal(kept[0].Data, &rec); err != nil || rec.Secret != "firewall-admin" || rec.Target != target {
		t.Errorf("kept %+v, %v", rec, err)
	}
}

// An SSH key in nocturn's own vault: it logs in as the user the owner set, at the hosts they named,
// the port 22 folded away; an encrypted key or one with a header is refused.
func TestSSH_VaultKey(t *testing.T) {
	coll := &fakeCollection{material: map[string]secret.Material{}}
	w, dir := secretWorkspace(t, coll, nil)
	vault, err := OpenVault(w.sec.master, dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	priv, _ := sshtest.NewKey(t)
	meta := VaultSecret{SSHUser: "deploy", Destinations: []string{"NAS.example:22", "fw.example:2222"}}
	if err := SetVaultSecret(dir, vault, "deploy-key", sshtest.PEM(t, priv, ""), meta); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string]struct {
		value []byte
		meta  VaultSecret
	}{
		"encrypted":  {sshtest.PEM(t, priv, "pw"), VaultSecret{SSHUser: "deploy", Destinations: []string{"nas.example"}}},
		"not a key":  {[]byte("hunter2"), VaultSecret{SSHUser: "deploy", Destinations: []string{"nas.example"}}},
		"a header":   {sshtest.PEM(t, priv, ""), VaultSecret{SSHUser: "deploy", Header: "X-Key", Destinations: []string{"nas.example"}}},
		"a bad user": {sshtest.PEM(t, priv, ""), VaultSecret{SSHUser: "-x", Destinations: []string{"nas.example"}}},
		"a bad host": {sshtest.PEM(t, priv, ""), VaultSecret{SSHUser: "deploy", Destinations: []string{"nas.example:0"}}},
	} {
		if err := SetVaultSecret(dir, vault, "bad", bad.value, bad.meta); err == nil {
			t.Errorf("%s: stored", name)
		}
	}
	if err := w.Reload(); err != nil {
		t.Fatal(err)
	}
	w.SyncSecrets(t.Context())
	n, ok := w.perms.cur.Load().tree.Node("secret/vault/deploy-key")
	if !ok || !slices.Equal(n.Destinations, []string{"nas.example", "fw.example:2222"}) {
		t.Fatalf("node = %+v, %v", n, ok)
	}
	at, _ := sshgate.ParseEndpoint("nas.example")
	ctx := permtree.WithHolder(t.Context(), permtree.InChat("c1"))
	if user, err := w.named.Login(ctx, "vault/deploy-key", at); err != nil || user != "deploy" {
		t.Errorf("Login = %q, %v", user, err)
	}
	if _, err := w.named.Login(permtree.WithHolder(t.Context(), permtree.Agent("backup")), "vault/deploy-key", at); err == nil {
		t.Error("an agent without a cell found a login")
	}
	at.User = "root"
	if _, err := w.named.Login(ctx, "vault/deploy-key", at); err == nil {
		t.Error("logged in as a user the secret does not name")
	}
}
