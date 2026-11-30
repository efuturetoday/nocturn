package ssh_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/ssh"
	"github.com/efuturetoday/nocturn/internal/ssh/sshtest"
	"github.com/efuturetoday/nocturn/internal/sshgate"
)

var errNoSuchKey = errors.New("no such key")

// keys is a secret that logs in as one user at one address.
type keys struct {
	alias, address, user string
	key                  ssh.Key

	mu       sync.Mutex
	asked    int // Key's gate checks
	resolved int // how often the value was resolved
	deny     bool
}

func (k *keys) Login(_ context.Context, alias string, at sshgate.Endpoint) (string, error) {
	if alias != k.alias {
		return "", errNoSuchKey
	}
	if at.Address() != k.address {
		return "", errors.New(at.Address() + " is not a destination of " + alias)
	}
	return k.user, nil
}

func (k *keys) Key(_ context.Context, alias, address string) (func(context.Context) (ssh.Key, error), error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.asked++
	if k.deny || alias != k.alias || address != k.address {
		return nil, gate.ErrDeniedDeclined
	}
	return func(context.Context) (ssh.Key, error) {
		k.mu.Lock()
		defer k.mu.Unlock()
		k.resolved++
		return k.key, nil
	}, nil
}

// gatekeeper is the permission machinery: it records every action, decides the command's by
// cmd, and asks about a host key, approving it when trust is set.
type gatekeeper struct {
	mu      sync.Mutex
	actions []gate.Action
	cmd     gate.Ruling
	trust   bool
}

func (g *gatekeeper) Decide(_ context.Context, a gate.Action) gate.Ruling {
	g.mu.Lock()
	defer g.mu.Unlock()
	if a.Kind == a.Tool {
		return gate.Allowed() // the name check
	}
	g.actions = append(g.actions, a)
	if a.Kind == sshgate.HostKeyKind {
		return gate.AskWith(gate.RecallNever)
	}
	return g.cmd
}

func (g *gatekeeper) Ask(_ context.Context, a gate.Action, _ gate.Recall, _ []gate.Grant) (bool, gate.Grant, gate.Recall, error) {
	return g.trust, gate.Grant{Kind: a.Kind, Target: a.Target}, gate.RecallNever, nil
}

func (g *gatekeeper) seen() []gate.Action {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.actions)
}

type fixture struct {
	srv   *sshtest.Server
	keys  *keys
	gk    *gatekeeper
	known *ssh.KnownHosts
	scan  *secret.Scanner
	store *secret.Store
	tool  agentkit.Tool
	ctx   context.Context
}

func setup(t *testing.T, limits ssh.Limits) *fixture {
	t.Helper()
	priv, signer := sshtest.NewKey(t)
	srv := sshtest.Start(t, "admin", signer.PublicKey())
	f := &fixture{
		srv:   srv,
		keys:  &keys{alias: "fw-admin", address: "127.0.0.1:" + srv.Port(), user: "admin", key: ssh.Key{PrivateKey: sshtest.PEM(t, priv, "")}},
		gk:    &gatekeeper{cmd: gate.Allowed(), trust: true},
		known: ssh.OpenKnownHosts(filepath.Join(t.TempDir(), "ssh-hosts.json")),
		store: secret.NewStore(),
	}
	f.scan = secret.NewScanner(f.store)
	tool, err := ssh.Tool(ssh.Config{Keys: f.keys, Known: f.known, Scanner: f.scan, Limits: limits})
	if err != nil {
		t.Fatal(err)
	}
	f.tool = tool
	ctx := permtree.WithHolder(context.Background(), permtree.InChat("c1"))
	f.ctx = gate.With(ctx, f.gk, gate.NewMemGrants(), f.gk)
	return f
}

func (f *fixture) call(t *testing.T, command string, extra ...string) (ssh.Result, error) {
	t.Helper()
	args := map[string]any{"host": f.keys.address, "command": command, "as": f.keys.alias}
	for i := 0; i+1 < len(extra); i += 2 {
		args[extra[i]] = extra[i+1]
	}
	if v, ok := args["timeout"].(string); ok {
		var n int
		_ = json.Unmarshal([]byte(v), &n)
		args["timeout"] = n
	}
	raw, _ := json.Marshal(args)
	out, err := agentkit.ToolSet{ssh.ExecTool: f.tool}.Call(f.ctx, ssh.ExecTool, string(raw))
	if err != nil {
		return ssh.Result{}, err
	}
	var res ssh.Result
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("result %q: %v", out, err)
	}
	return res, nil
}

func TestExec_RunsExactlyTheWordsWritten(t *testing.T) {
	f := setup(t, ssh.Limits{})
	res, err := f.call(t, `echo 'a b' ';' rm "-rf" /`)
	if err != nil {
		t.Fatal(err)
	}
	if res.ExitCode != 0 || res.Stdout != "a b ; rm -rf /\n" {
		t.Errorf("result = %+v", res)
	}
	want := sshgate.Argv{"echo", "a b", ";", "rm", "-rf", "/"}
	if ran := f.srv.Ran(); len(ran) != 1 || !slices.Equal(ran[0], want) {
		t.Errorf("the server ran %q, want %q", ran, want)
	}

	acts := f.gk.seen()
	if len(acts) != 2 || acts[0].Kind != sshgate.Kind || acts[1].Kind != sshgate.HostKeyKind {
		t.Fatalf("actions = %+v, want the command's then the host key's", acts)
	}
	if got := acts[0].Target; got != "admin@"+f.keys.address+" echo 'a b' ';' rm -rf /" {
		t.Errorf("command target = %q", got)
	}
	if acts[0].Tool != ssh.ExecTool {
		t.Errorf("the check names tool %q", acts[0].Tool)
	}
	hk, ok, err := f.known.Lookup(f.keys.address)
	if err != nil || !ok || hk.By != "chat:c1" || !strings.HasPrefix(hk.Fingerprint, "SHA256:") {
		t.Fatalf("trusted = %+v, %v, %v", hk, ok, err)
	}
	if acts[1].Target != sshgate.HostKeyTarget(f.keys.address, hk.Type, hk.Fingerprint) {
		t.Errorf("host key target = %q", acts[1].Target)
	}

	// The second time the host is known: nobody is asked about its key.
	if _, err := f.call(t, "echo again"); err != nil {
		t.Fatal(err)
	}
	if acts := f.gk.seen(); len(acts) != 3 || acts[2].Kind != sshgate.Kind {
		t.Errorf("actions = %+v", acts)
	}
}

// A command a shell would interpret is refused before anything is asked or any connection made.
func TestExec_RefusesShellSyntaxBeforeAnything(t *testing.T) {
	f := setup(t, ssh.Limits{})
	for _, cmd := range []string{"echo hi; rm -rf /", "echo $(id)", "echo hi && id", "echo hi | sh", "echo `id`", "echo hi\nid", "cat ~/.ssh/id_rsa", "rm -rf /*"} {
		if _, err := f.call(t, cmd); !errors.Is(err, sshgate.ErrCommand) {
			t.Errorf("%q: err = %v, want ErrCommand", cmd, err)
		}
	}
	n := f.srv.Handshakes()
	if len(f.gk.seen()) != 0 || n != 0 {
		t.Errorf("asked %d times, %d connections", len(f.gk.seen()), n)
	}
}

func TestExec_DeniedCommandNeverConnects(t *testing.T) {
	f := setup(t, ssh.Limits{})
	f.gk.cmd = gate.Denied()
	if _, err := f.call(t, "echo hi"); !errors.Is(err, gate.ErrDenied) {
		t.Fatalf("err = %v", err)
	}
	n := f.srv.Handshakes()
	if n != 0 || f.keys.asked != 0 {
		t.Errorf("%d connections, the key asked %d times", n, f.keys.asked)
	}
}

func TestExec_UntrustedHostKeyIsNotKept(t *testing.T) {
	f := setup(t, ssh.Limits{})
	f.gk.trust = false
	if _, err := f.call(t, "echo hi"); !errors.Is(err, gate.ErrDenied) {
		t.Fatalf("err = %v", err)
	}
	if hosts, _ := f.known.List(); len(hosts) != 0 {
		t.Errorf("trusted %+v", hosts)
	}
	if len(f.srv.Ran()) != 0 || f.keys.asked != 0 {
		t.Error("a command ran, or the key was asked for, on a host nobody trusted")
	}
}

// A host that presents another key than the trusted one is refused, the key is never resolved, and
// nothing asks to trust the new key until the owner removed the old one.
func TestExec_ChangedHostKeyIsRefused(t *testing.T) {
	f := setup(t, ssh.Limits{})
	if _, err := f.call(t, "echo hi"); err != nil {
		t.Fatal(err)
	}
	resolved := f.keys.resolved
	f.srv.Rekey(t)
	_, err := f.call(t, "echo hi")
	if !errors.Is(err, ssh.ErrHostKeyChanged) {
		t.Fatalf("err = %v, want ErrHostKeyChanged", err)
	}
	if !strings.Contains(err.Error(), "remove the trusted key") {
		t.Errorf("the refusal does not say what to do: %v", err)
	}
	// It names where the owner does it: the SSH extension's page, or the command line.
	if !strings.Contains(err.Error(), "Extensions › SSH") || !strings.Contains(err.Error(), "nocturn ssh forget") {
		t.Errorf("the refusal does not say where the key is removed: %v", err)
	}
	if f.keys.resolved != resolved || len(f.srv.Ran()) != 1 {
		t.Error("the key was resolved or a command ran for a host with a changed key")
	}
	for _, a := range f.gk.seen()[2:] {
		if a.Kind == sshgate.HostKeyKind {
			t.Error("asked to trust a changed key")
		}
	}

	had, err := f.known.Forget(f.keys.address)
	if err != nil || !had {
		t.Fatalf("Forget = %v, %v", had, err)
	}
	if _, err := f.call(t, "echo hi"); err != nil {
		t.Fatalf("after the owner removed the old key: %v", err)
	}
	if acts := f.gk.seen(); acts[len(acts)-1].Kind != sshgate.HostKeyKind {
		t.Error("the new key was not asked about")
	}
}

func TestExec_ExitCodeAndStderr(t *testing.T) {
	f := setup(t, ssh.Limits{})
	res, err := f.call(t, "fail")
	if err != nil {
		t.Fatal(err)
	}
	if res.ExitCode != 3 || res.Stderr != "it failed\n" {
		t.Errorf("result = %+v", res)
	}
	res, _ = f.call(t, "nosuch")
	if res.ExitCode != 127 {
		t.Errorf("result = %+v", res)
	}
}

func TestExec_OutputIsCutWithAMarker(t *testing.T) {
	f := setup(t, ssh.Limits{MaxOutput: 1000})
	res, err := f.call(t, "flood")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(res.Stdout, strings.Repeat("x", 1000)+"\n[nocturn: 99000 more bytes not shown]") {
		t.Errorf("stdout = %.80q… (%d bytes)", res.Stdout, len(res.Stdout))
	}
}

func TestExec_Timeout(t *testing.T) {
	f := setup(t, ssh.Limits{MaxTimeout: 2 * time.Second})
	if _, err := f.call(t, "sleep", "timeout", "3"); err == nil || !strings.Contains(err.Error(), "at most 2 seconds") {
		t.Errorf("a timeout over the limit: %v", err)
	}
	start := time.Now()
	res, err := f.call(t, "sleep", "timeout", "1")
	if err != nil {
		t.Fatal(err)
	}
	if !res.TimedOut || res.ExitCode != -1 || !strings.Contains(res.Stderr, "stopped after 1s") {
		t.Errorf("result = %+v", res)
	}
	if d := time.Since(start); d > 4*time.Second {
		t.Errorf("took %s", d)
	}
}

func TestExec_EncryptedKeyNeedsItsPassphrase(t *testing.T) {
	f := setup(t, ssh.Limits{})
	priv, signer := sshtest.NewKey(t)
	f.srv.Allow(signer.PublicKey())
	f.keys.key = ssh.Key{PrivateKey: sshtest.PEM(t, priv, "correct horse")}
	_, err := f.call(t, "echo hi")
	if err == nil || !strings.Contains(err.Error(), "no passphrase") {
		t.Fatalf("err = %v", err)
	}
	f.keys.key.Passphrase = []byte("correct horse")
	if _, err := f.call(t, "echo hi"); err != nil {
		t.Fatal(err)
	}
}

// What the scanner learns of a key: an echo of the passphrase, of the key or of one of its lines is
// redacted from whatever comes back.
func TestExec_ScannerLearnsTheKey(t *testing.T) {
	f := setup(t, ssh.Limits{})
	priv, signer := sshtest.NewKey(t)
	f.srv.Allow(signer.PublicKey())
	pem := sshtest.PEM(t, priv, "a long enough passphrase")
	f.keys.key = ssh.Key{PrivateKey: pem, Passphrase: []byte("a long enough passphrase")}
	if _, err := f.call(t, "echo hi"); err != nil {
		t.Fatal(err)
	}
	line := strings.Split(string(pem), "\n")[1]
	for _, leaked := range []string{"a long enough passphrase", string(pem), line} {
		if got := string(f.scan.RedactIngress([]byte("out: " + leaked))); strings.Contains(got, leaked) {
			t.Errorf("not redacted: %.60q", leaked)
		}
	}
}

func TestExec_StoredSecretInTheCommandIsRefused(t *testing.T) {
	f := setup(t, ssh.Limits{})
	f.store.Set("vault-token", []byte("tok-0123456789abcdef"))
	_, err := f.call(t, "echo tok-0123456789abcdef")
	if err == nil || strings.Contains(err.Error(), "tok-") {
		t.Fatalf("err = %v", err)
	}
	if len(f.gk.seen()) != 0 {
		t.Error("asked about a command that carries a secret")
	}
}

func TestExec_LoginComesFromTheSecret(t *testing.T) {
	f := setup(t, ssh.Limits{})
	raw, _ := json.Marshal(map[string]any{"host": "elsewhere.example", "command": "echo hi", "as": "fw-admin"})
	if _, err := (agentkit.ToolSet{ssh.ExecTool: f.tool}).Call(f.ctx, ssh.ExecTool, string(raw)); err == nil || !strings.Contains(err.Error(), "not a destination") {
		t.Fatalf("err = %v", err)
	}
	if len(f.gk.seen()) != 0 {
		t.Error("asked about a host the secret does not go to")
	}
}

func TestKnownHosts(t *testing.T) {
	_, a := sshtest.NewKey(t)
	_, b := sshtest.NewKey(t)
	k := ssh.OpenKnownHosts(filepath.Join(t.TempDir(), "ssh-hosts.json"))
	ha := ssh.HostKeyOf("fw.example", a.PublicKey())
	if err := k.Trust(ha); err != nil {
		t.Fatal(err)
	}
	if err := k.Trust(ha); err != nil {
		t.Errorf("trusting the same key again: %v", err)
	}
	if err := k.Trust(ssh.HostKeyOf("fw.example", b.PublicKey())); !errors.Is(err, ssh.ErrHostKeyChanged) {
		t.Errorf("trusting another key for the host: %v", err)
	}
	if err := k.Trust(ssh.HostKeyOf("fw.example:2222", b.PublicKey())); err != nil {
		t.Errorf("another port is another host: %v", err)
	}
	hosts, err := k.List()
	if err != nil || len(hosts) != 2 || hosts[0].Host != "fw.example" || hosts[0].Added.IsZero() {
		t.Fatalf("List = %+v, %v", hosts, err)
	}
	pk, err := hosts[0].PublicKey()
	if err != nil || string(pk.Marshal()) != string(a.PublicKey().Marshal()) {
		t.Errorf("PublicKey = %v", err)
	}
	if had, _ := k.Forget("nope"); had {
		t.Error("forgot a host that was not there")
	}
	if had, err := k.Forget("fw.example"); !had || err != nil {
		t.Errorf("Forget = %v, %v", had, err)
	}
	if _, ok, _ := k.Lookup("fw.example"); ok {
		t.Error("still trusted")
	}
	if err := k.Trust(ssh.HostKey{Host: "x", Type: "ssh-ed25519", Key: "garbage"}); err == nil {
		t.Error("trusted a key that does not parse")
	}
}

func TestCheckKey(t *testing.T) {
	priv, _ := sshtest.NewKey(t)
	if err := ssh.CheckKey(sshtest.PEM(t, priv, "")); err != nil {
		t.Error(err)
	}
	if err := ssh.CheckKey(sshtest.PEM(t, priv, "pw")); err == nil || !strings.Contains(err.Error(), "passphrase") {
		t.Errorf("encrypted: %v", err)
	}
	if err := ssh.CheckKey([]byte("not a key")); err == nil {
		t.Error("accepted garbage")
	}
}
