package ssh

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"time"

	xssh "golang.org/x/crypto/ssh"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/sshgate"
)

// ExecTool is the name of the tool that runs a command on a host.
const ExecTool = "ssh_exec"

// The limits a Limits field left at zero takes.
const (
	DefaultTimeout    = time.Minute
	DefaultMaxTimeout = 10 * time.Minute
	DefaultMaxOutput  = 64 << 10
)

// Limits bound one command: how long it runs when the call names no timeout, the longest a call may
// name, and how many bytes of stdout and of stderr each come back. A zero field is its default.
type Limits struct {
	Timeout    time.Duration
	MaxTimeout time.Duration
	MaxOutput  int
}

func (l Limits) withDefaults() Limits {
	if l.Timeout <= 0 {
		l.Timeout = DefaultTimeout
	}
	if l.MaxTimeout <= 0 {
		l.MaxTimeout = DefaultMaxTimeout
	}
	l.Timeout = min(l.Timeout, l.MaxTimeout)
	if l.MaxOutput <= 0 {
		l.MaxOutput = DefaultMaxOutput
	}
	return l
}

// Key is the material a secret holds for SSH: a private key in OpenSSH or PEM form, and the
// passphrase it is encrypted with, when it is.
type Key struct {
	PrivateKey []byte
	Passphrase []byte
}

// Keys is where a command's key comes from: the workspace's secret nodes, by alias. The model names
// the alias; the destinations and the login are the secret's, and the value never leaves the host.
type Keys interface {
	// Login is the user the secret logs in as at the endpoint's address: the one its destination
	// there names, or, when it names several, the one the endpoint asks for. It reads metadata and
	// asks nobody: an alias that is no SSH key, an address that is not one of its destinations, or a
	// secret the tree does not offer the caller is an error the model may read, before anybody is
	// asked about the command. It resolves no value.
	Login(ctx context.Context, alias string, at sshgate.Endpoint) (string, error)
	// Key asks the permission tree whether the call may use the secret at the address (the secret
	// Kind, "<alias>@<address>") and returns how to resolve it, host-side. The tool resolves it only
	// once the host has proven its trusted key, so a host that fails to never makes the key leave
	// the store.
	Key(ctx context.Context, alias, address string) (func(context.Context) (Key, error), error)
}

// HostKeys is where the host keys a person trusted are kept: KnownHosts, a workspace's
// ssh-hosts.json, is one. Lookup answers the key trusted for an address; Trust keeps one, refusing
// (ErrHostKeyChanged) a different key for a host that has one.
type HostKeys interface {
	Lookup(address string) (HostKey, bool, error)
	Trust(HostKey) error
}

var _ HostKeys = (*KnownHosts)(nil)

// Config is what the tool needs.
type Config struct {
	Keys  Keys
	Known HostKeys
	// Scanner learns the key and its passphrase, so output that echoes either is redacted, and scans
	// the command before it leaves: a command is model output sent to a third party.
	Scanner *secret.Scanner
	Limits  Limits
	// Dial connects to "host:port"; nil is a net.Dialer.
	Dial func(ctx context.Context, network, address string) (net.Conn, error)
	Log  *slog.Logger
}

// Tool is ssh_exec over cfg.
func Tool(cfg Config) (agentkit.Tool, error) {
	if cfg.Keys == nil || cfg.Known == nil || cfg.Scanner == nil {
		return nil, errors.New("ssh: a tool needs keys, known hosts and a leak scanner")
	}
	cfg.Limits = cfg.Limits.withDefaults()
	if cfg.Dial == nil {
		d := &net.Dialer{}
		cfg.Dial = d.DialContext
	}
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}
	r := &runner{cfg: cfg}
	return agentkit.NewTool(ExecTool,
		"Run one command on a server over SSH, authenticated with an SSH key from secret_list (pass its alias as `as`; the host must be one of its destinations). "+
			"No shell interprets the command: it runs with exactly the words written, quoted as in a shell. ; | & > < $ ` * ? ~ are refused unquoted, a backslash in a word always; "+
			"run a pipeline or a glob as `sh -c '…'`. Returns {exitCode, stdout, stderr}; long output is cut. It may require approval.",
		r.call,
		agentkit.WithSchema(agentkit.Object(
			agentkit.Prop("host", agentkit.String("The server: a host name or IPv4 address, with :port when not 22")),
			agentkit.Prop("command", agentkit.String("The command line, e.g. `systemctl status nginx`")),
			agentkit.Prop("as", agentkit.String("The alias of the SSH key secret to log in with (secret_list). You never see its value.")),
			agentkit.Prop("timeout", agentkit.Integer(fmt.Sprintf("Seconds the command may run (default %d, at most %d)", int(cfg.Limits.Timeout.Seconds()), int(cfg.Limits.MaxTimeout.Seconds())))),
		).Require("host", "command", "as")),
	)
}

type runner struct {
	cfg Config
}

// Result is what a command gives back.
type Result struct {
	ExitCode int    `json:"exitCode"`
	Signal   string `json:"signal,omitempty"`
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	TimedOut bool   `json:"timedOut,omitempty"`
}

func (r *runner) call(ctx context.Context, args string) (string, error) {
	var a struct {
		Host    string `json:"host"`
		Command string `json:"command"`
		As      string `json:"as"`
		Timeout int    `json:"timeout"`
	}
	if err := json.Unmarshal([]byte(args), &a); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	at, err := sshgate.ParseEndpoint(a.Host)
	if err != nil {
		return "", err
	}
	argv, err := sshgate.Parse(a.Command)
	if err != nil {
		return "", err
	}
	if a.As == "" {
		return "", errors.New(`name the SSH key to log in with as "as" (secret_list lists them)`)
	}
	timeout := r.cfg.Limits.Timeout
	if a.Timeout < 0 {
		return "", errors.New("timeout: a number of seconds")
	}
	if a.Timeout > 0 {
		timeout = time.Duration(a.Timeout) * time.Second
		if timeout > r.cfg.Limits.MaxTimeout {
			return "", fmt.Errorf("timeout: at most %d seconds", int(r.cfg.Limits.MaxTimeout.Seconds()))
		}
	}
	// What leaves for the host is model output: a stored secret in it is refused, without saying which.
	if err := r.cfg.Scanner.ScanEgress(argv.Wire()); err != nil {
		return "", errors.New("the command was refused: it carries something that must not leave this machine")
	}

	user, err := r.cfg.Keys.Login(ctx, a.As, at)
	if err != nil {
		return "", err
	}
	at.User = user
	address := at.Address()
	log := r.cfg.Log.With("host", address, "user", user, "secret", a.As)

	// The command, on this host as this login: the permission tree's ssh rule decides.
	if err := gate.Check(secret.WithNamed(ctx, a.As), gate.Action{Kind: sshgate.Kind, Target: sshgate.Target(at, argv)}); err != nil {
		return "", err
	}
	trusted, err := r.hostKey(ctx, at, log)
	if err != nil {
		return "", err
	}
	resolve, err := r.cfg.Keys.Key(ctx, a.As, address)
	if err != nil {
		return "", err
	}
	// Called by the handshake after the host key was verified, never before. Its failure is the
	// one to report: the handshake would only say that no method authenticated.
	var keyErr error
	signers := func() ([]xssh.Signer, error) {
		key, err := resolve(ctx)
		if err == nil {
			var s xssh.Signer
			if s, err = r.signer(key); err == nil {
				return []xssh.Signer{s}, nil
			}
		}
		keyErr = fmt.Errorf("secret %q: %w", a.As, err)
		return nil, keyErr
	}

	res, err := r.run(ctx, at, trusted, signers, argv, timeout)
	if keyErr != nil {
		err = keyErr
	}
	if err != nil {
		log.Warn("ssh command failed", "err", err)
		return "", err
	}
	log.Info("ssh command ran", "exit", res.ExitCode, "timedOut", res.TimedOut)
	out, err := json.Marshal(res)
	return string(out), err
}

// signer parses the key, with its passphrase when it has one, and lets the scanner learn both: the
// whole key, each of its lines and the passphrase, so an echo of any is redacted.
func (r *runner) signer(k Key) (xssh.Signer, error) {
	known := [][]byte{k.PrivateKey, k.Passphrase}
	for line := range bytes.SplitSeq(k.PrivateKey, []byte("\n")) {
		if l := bytes.TrimSpace(line); len(l) > 0 && !bytes.HasPrefix(l, []byte("-----")) {
			known = append(known, l)
		}
	}
	r.cfg.Scanner.Remember(known...)
	var (
		s   xssh.Signer
		err error
	)
	if len(k.Passphrase) > 0 {
		s, err = xssh.ParsePrivateKeyWithPassphrase(k.PrivateKey, k.Passphrase)
	} else {
		s, err = xssh.ParsePrivateKey(k.PrivateKey)
	}
	var missing *xssh.PassphraseMissingError
	switch {
	case errors.As(err, &missing):
		return nil, errors.New("the key is encrypted and the secret holds no passphrase for it")
	case err != nil:
		return nil, errors.New("the secret holds no private key that can be read") // never the parser's words: they may quote the key
	}
	return s, nil
}

// CheckKey reports whether key is a private key a command could log in with, unencrypted: what a
// command beside the daemon checks before putting one into nocturn's own vault.
func CheckKey(key []byte) error {
	_, err := xssh.ParsePrivateKey(key)
	var missing *xssh.PassphraseMissingError
	switch {
	case errors.As(err, &missing):
		return errors.New("the key is protected by a passphrase; the vault is encrypted already, so store a copy without one (ssh-keygen -p -N '' -f <copy>)")
	case err != nil:
		return errors.New("not a private key in OpenSSH or PEM form")
	}
	return nil
}

// hostKey is the key trusted for the endpoint's host. A host nobody trusted yet is asked about:
// its key is fetched by a connection that ends before anything is authenticated, shown to a person
// (sshgate.HostKeyKind), and kept once approved.
func (r *runner) hostKey(ctx context.Context, at sshgate.Endpoint, log *slog.Logger) (HostKey, error) {
	address := at.Address()
	trusted, ok, err := r.cfg.Known.Lookup(address)
	if err != nil {
		return HostKey{}, fmt.Errorf("the trusted host keys cannot be read, so no host is trusted: %w", err)
	}
	if ok {
		return trusted, nil
	}
	key, err := r.probe(ctx, at)
	if err != nil {
		return HostKey{}, err
	}
	hk := HostKeyOf(address, key)
	if err := gate.Check(ctx, gate.Action{Kind: sshgate.HostKeyKind, Target: sshgate.HostKeyTarget(address, hk.Type, hk.Fingerprint)}); err != nil {
		return HostKey{}, fmt.Errorf("the host key of %s (%s) was not trusted: %w", address, hk.Fingerprint, err)
	}
	if h, ok := permtree.HolderOf(ctx); ok {
		hk.By = string(h)
	}
	if err := r.cfg.Known.Trust(hk); err != nil {
		return HostKey{}, err
	}
	log.Info("ssh host key trusted", "type", hk.Type, "fingerprint", hk.Fingerprint)
	return hk, nil
}

// errProbed ends the probe's handshake once the host has shown its key.
var errProbed = errors.New("ssh: host key read")

// probe connects only to read the host's key, and closes before authenticating.
func (r *runner) probe(ctx context.Context, at sshgate.Endpoint) (xssh.PublicKey, error) {
	var got xssh.PublicKey
	cfg := &xssh.ClientConfig{
		User:              "nocturn",
		HostKeyAlgorithms: probeAlgorithms,
		HostKeyCallback: func(_ string, _ net.Addr, key xssh.PublicKey) error {
			got = key
			return errProbed
		},
	}
	c, err := r.handshake(ctx, at, cfg, 30*time.Second)
	if c != nil {
		_ = c.Close()
	}
	if got == nil {
		if err == nil {
			err = errors.New("no host key")
		}
		return nil, fmt.Errorf("could not read the host key of %s: %w", at.Address(), err)
	}
	return got, nil
}

// handshake dials and runs the SSH handshake within limit, or until ctx ends.
func (r *runner) handshake(ctx context.Context, at sshgate.Endpoint, cfg *xssh.ClientConfig, limit time.Duration) (*xssh.Client, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	conn, err := r.cfg.Dial(ctx, "tcp", at.Dial())
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	c, chans, reqs, err := xssh.NewClientConn(conn, at.Dial(), cfg)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	if !stop() {
		_ = c.Close()
		return nil, ctx.Err()
	}
	return xssh.NewClient(c, chans, reqs), nil
}

// run logs in with the trusted host key and the signers, and runs argv within timeout.
func (r *runner) run(ctx context.Context, at sshgate.Endpoint, trusted HostKey, signers func() ([]xssh.Signer, error), argv sshgate.Argv, timeout time.Duration) (Result, error) {
	cfg := &xssh.ClientConfig{
		User:              at.User,
		Auth:              []xssh.AuthMethod{xssh.PublicKeysCallback(signers)},
		HostKeyAlgorithms: algorithmsFor(trusted.Type),
		HostKeyCallback:   verify(trusted),
	}
	client, err := r.handshake(ctx, at, cfg, 30*time.Second)
	if err != nil {
		if errors.Is(err, ErrHostKeyChanged) {
			r.cfg.Log.Error("ssh host key changed: refused", "host", at.Address(), "trusted", trusted.Fingerprint, "err", err)
			return Result{}, fmt.Errorf("%w. Refused: this may be someone in between. The owner must remove the trusted key of %s (Extensions › SSH in the app, or nocturn ssh forget) before a new one can be approved", err, at.Address())
		}
		return Result{}, fmt.Errorf("ssh to %s as %s: %w", at.Address(), at.User, err)
	}
	defer func() { _ = client.Close() }()
	session, err := client.NewSession()
	if err != nil {
		return Result{}, err
	}
	defer func() { _ = session.Close() }()
	stdout := &capped{max: r.cfg.Limits.MaxOutput}
	stderr := &capped{max: r.cfg.Limits.MaxOutput}
	session.Stdout, session.Stderr = stdout, stderr
	if err := session.Start(argv.Wire()); err != nil {
		return Result{}, err
	}
	done := make(chan error, 1)
	go func() { done <- session.Wait() }()

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	var res Result
	select {
	case err = <-done:
	case <-timer.C:
		res.TimedOut = true
		_ = session.Signal(xssh.SIGKILL)
		_ = client.Close()
		err = <-done
	case <-ctx.Done():
		_ = session.Signal(xssh.SIGKILL)
		_ = client.Close()
		<-done
		return Result{}, ctx.Err()
	}
	var exit *xssh.ExitError
	var missing *xssh.ExitMissingError
	switch {
	case err == nil:
	case errors.As(err, &exit):
		res.ExitCode, res.Signal = exit.ExitStatus(), exit.Signal()
	case errors.As(err, &missing), res.TimedOut:
		res.ExitCode = -1
	default:
		return Result{}, err
	}
	res.Stdout, res.Stderr = stdout.String(), stderr.String()
	if res.TimedOut {
		res.Stderr += fmt.Sprintf("\n[nocturn: stopped after %s]", timeout)
	}
	return res, nil
}

// capped keeps the first max bytes written to it and counts the rest.
type capped struct {
	max     int
	buf     bytes.Buffer
	dropped int
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.buf.Len(); room > 0 {
		c.buf.Write(p[:min(room, len(p))])
		c.dropped += max(0, len(p)-room)
	} else {
		c.dropped += len(p)
	}
	return len(p), nil
}

// String is what was kept, as valid UTF-8, with a marker saying how much was cut.
func (c *capped) String() string {
	s := strings.ToValidUTF8(c.buf.String(), "�")
	if c.dropped > 0 {
		s += fmt.Sprintf("\n[nocturn: %d more bytes not shown]", c.dropped)
	}
	return s
}
