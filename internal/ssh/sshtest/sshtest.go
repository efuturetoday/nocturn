// Package sshtest is an SSH server in the test process, for the tests of what runs commands over
// SSH. It runs no shell and no program: an exec request's command is read back into words with
// sshgate.Parse, which is what a POSIX login shell splits it into, recorded, and answered as a few
// programs would (Run).
package sshtest

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/pem"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	xssh "golang.org/x/crypto/ssh"

	"github.com/efuturetoday/nocturn/internal/sshgate"
)

// Server is the server. Its zero value is not usable; Start one.
type Server struct {
	listener net.Listener
	user     string

	mu         sync.Mutex
	hostKey    xssh.Signer
	allowed    xssh.PublicKey
	commands   []sshgate.Argv
	handshakes int
}

// NewKey is a fresh Ed25519 key and its signer.
func NewKey(t testing.TB) (ed25519.PrivateKey, xssh.Signer) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s, err := xssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return priv, s
}

// PEM is a private key in OpenSSH form, encrypted when passphrase is not empty.
func PEM(t testing.TB, priv ed25519.PrivateKey, passphrase string) []byte {
	t.Helper()
	var (
		b   *pem.Block
		err error
	)
	if passphrase == "" {
		b, err = xssh.MarshalPrivateKey(priv, "")
	} else {
		b, err = xssh.MarshalPrivateKeyWithPassphrase(priv, "", []byte(passphrase))
	}
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(b)
}

// Start serves on 127.0.0.1 until the test ends, letting user log in with client's key.
func Start(t testing.TB, user string, client xssh.PublicKey) *Server {
	t.Helper()
	_, hk := NewKey(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{listener: l, hostKey: hk, user: user, allowed: client}
	t.Cleanup(func() { _ = l.Close() })
	go s.serve()
	return s
}

// Port is the server's port, for an endpoint "127.0.0.1:<port>".
func (s *Server) Port() string {
	_, p, _ := net.SplitHostPort(s.listener.Addr().String())
	return p
}

// HostKey is the key the server presents now.
func (s *Server) HostKey() xssh.PublicKey {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hostKey.PublicKey()
}

// Rekey gives the server a new host key: what a man in the middle, or a reinstalled host, presents.
func (s *Server) Rekey(t testing.TB) {
	_, hk := NewKey(t)
	s.mu.Lock()
	s.hostKey = hk
	s.mu.Unlock()
}

// Allow makes key the one the user logs in with.
func (s *Server) Allow(key xssh.PublicKey) {
	s.mu.Lock()
	s.allowed = key
	s.mu.Unlock()
}

// Ran is every command run so far, as the server received it.
func (s *Server) Ran() []sshgate.Argv {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.commands)
}

// Handshakes is how many connections were made.
func (s *Server) Handshakes() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.handshakes
}

func (s *Server) serve() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		go s.handle(conn)
	}
}

func (s *Server) handle(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	s.mu.Lock()
	cfg := &xssh.ServerConfig{
		PublicKeyCallback: func(meta xssh.ConnMetadata, key xssh.PublicKey) (*xssh.Permissions, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			if meta.User() == s.user && string(key.Marshal()) == string(s.allowed.Marshal()) {
				return &xssh.Permissions{}, nil
			}
			return nil, fmt.Errorf("unknown key for %s", meta.User())
		},
	}
	cfg.AddHostKey(s.hostKey)
	s.handshakes++
	s.mu.Unlock()
	_, chans, reqs, err := xssh.NewServerConn(conn, cfg)
	if err != nil {
		return
	}
	go xssh.DiscardRequests(reqs)
	for nc := range chans {
		if nc.ChannelType() != "session" {
			_ = nc.Reject(xssh.UnknownChannelType, "session only")
			continue
		}
		ch, creqs, err := nc.Accept()
		if err != nil {
			return
		}
		go s.session(ch, creqs)
	}
}

func (s *Server) session(ch xssh.Channel, reqs <-chan *xssh.Request) {
	defer func() { _ = ch.Close() }()
	for req := range reqs {
		if req.Type != "exec" {
			_ = req.Reply(false, nil)
			continue
		}
		var payload struct{ Command string }
		if err := xssh.Unmarshal(req.Payload, &payload); err != nil {
			_ = req.Reply(false, nil)
			return
		}
		_ = req.Reply(true, nil)
		argv, err := sshgate.Parse(payload.Command)
		if err != nil {
			_, _ = fmt.Fprintf(ch.Stderr(), "sh: %v\n", err)
			exit(ch, 2)
			return
		}
		s.mu.Lock()
		s.commands = append(s.commands, argv)
		s.mu.Unlock()
		exit(ch, Run(argv, ch))
		return
	}
}

func exit(ch xssh.Channel, status uint32) {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], status)
	_, _ = ch.SendRequest("exit-status", false, b[:])
}

// Run answers as a handful of programs would: echo, fail (status 3 and a line on stderr), flood
// (100 000 bytes), sleep (five seconds); anything else is not found (127).
func Run(argv sshgate.Argv, ch xssh.Channel) uint32 {
	switch argv[0] {
	case "echo":
		_, _ = fmt.Fprintln(ch, strings.Join(argv[1:], " "))
		return 0
	case "fail":
		_, _ = fmt.Fprintln(ch.Stderr(), "it failed")
		return 3
	case "flood":
		_, _ = ch.Write([]byte(strings.Repeat("x", 100_000)))
		return 0
	case "sleep":
		time.Sleep(5 * time.Second)
		return 0
	default:
		_, _ = fmt.Fprintf(ch.Stderr(), "%s: not found\n", argv[0])
		return 127
	}
}
