package ssh

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	xssh "golang.org/x/crypto/ssh"

	"github.com/efuturetoday/nocturn/internal/fsutil"
)

// ErrHostKeyChanged is returned when a host presents a key other than the one trusted for it. It is
// never trusted on the spot: the owner removes the old key first (Forget), and the next connection
// asks about the new one.
var ErrHostKeyChanged = errors.New("ssh: the host's key is not the one trusted for it")

// HostKey is one host's trusted key, as the workspace keeps it.
type HostKey struct {
	// Host is the host with its port when that is not 22 ("fw.example", "fw.example:2222").
	Host string `json:"host"`
	// Type is the key's algorithm ("ssh-ed25519"), Key its wire form in base64, Fingerprint its
	// SHA256 fingerprint as ssh-keygen prints it ("SHA256:…").
	Type        string `json:"type"`
	Key         string `json:"key"`
	Fingerprint string `json:"fingerprint"`
	// Added is when the owner trusted it, By the holder whose call asked.
	Added time.Time `json:"added"`
	By    string    `json:"by,omitempty"`
}

// HostKeyOf describes a host's key for address.
func HostKeyOf(address string, key xssh.PublicKey) HostKey {
	line := strings.TrimSpace(string(xssh.MarshalAuthorizedKey(key)))
	_, b64, _ := strings.Cut(line, " ")
	return HostKey{Host: address, Type: key.Type(), Key: b64, Fingerprint: xssh.FingerprintSHA256(key)}
}

// PublicKey parses the key back.
func (h HostKey) PublicKey() (xssh.PublicKey, error) {
	k, _, _, _, err := xssh.ParseAuthorizedKey([]byte(h.Type + " " + h.Key))
	return k, err
}

// knownFile is the on-disk shape.
type knownFile struct {
	Version int       `json:"version"`
	Hosts   []HostKey `json:"hosts"`
}

const knownVersion = 1

// KnownHosts is a workspace's trusted host keys, one per host, in one file outside the mount: what
// known_hosts is to OpenSSH, written only after the owner approved a key. Every call reads the file
// again, so a command beside the daemon and the daemon itself see each other's changes; a file that
// cannot be read trusts nothing and is not written over.
type KnownHosts struct {
	path string
	mu   sync.Mutex
}

// OpenKnownHosts is the store at path; the file need not exist yet.
func OpenKnownHosts(path string) *KnownHosts { return &KnownHosts{path: path} }

func (k *KnownHosts) read() ([]HostKey, error) {
	data, err := os.ReadFile(k.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f knownFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", k.path, err)
	}
	if f.Version != knownVersion {
		return nil, fmt.Errorf("%s: unsupported version %d", k.path, f.Version)
	}
	return f.Hosts, nil
}

func (k *KnownHosts) write(hosts []HostKey) error {
	slices.SortFunc(hosts, func(a, b HostKey) int { return strings.Compare(a.Host, b.Host) })
	data, err := json.MarshalIndent(knownFile{Version: knownVersion, Hosts: hosts}, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(k.path, append(data, '\n'), 0o600)
}

// List returns the trusted keys, sorted by host.
func (k *KnownHosts) List() ([]HostKey, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.read()
}

// Lookup returns the key trusted for address, if any.
func (k *KnownHosts) Lookup(address string) (HostKey, bool, error) {
	hosts, err := k.List()
	if err != nil {
		return HostKey{}, false, err
	}
	i := slices.IndexFunc(hosts, func(h HostKey) bool { return h.Host == address })
	if i < 0 {
		return HostKey{}, false, nil
	}
	return hosts[i], true, nil
}

// Trust keeps h as its host's key. The same key again is no change; a different key for a host that
// has one is ErrHostKeyChanged: trusting a new key takes the old one's removal first.
func (k *KnownHosts) Trust(h HostKey) error {
	if _, err := h.PublicKey(); err != nil {
		return fmt.Errorf("ssh: a host key that does not parse: %w", err)
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	hosts, err := k.read()
	if err != nil {
		return err
	}
	if i := slices.IndexFunc(hosts, func(o HostKey) bool { return o.Host == h.Host }); i >= 0 {
		if hosts[i].Type == h.Type && hosts[i].Key == h.Key {
			return nil
		}
		return fmt.Errorf("%w: %s has %s trusted", ErrHostKeyChanged, h.Host, hosts[i].Fingerprint)
	}
	if h.Added.IsZero() {
		h.Added = time.Now().UTC()
	}
	return k.write(append(hosts, h))
}

// Forget removes the key trusted for address, reporting whether there was one.
func (k *KnownHosts) Forget(address string) (bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	hosts, err := k.read()
	if err != nil {
		return false, err
	}
	n := len(hosts)
	hosts = slices.DeleteFunc(hosts, func(h HostKey) bool { return h.Host == address })
	if len(hosts) == n {
		return false, nil
	}
	return true, k.write(hosts)
}

// verify is the HostKeyCallback of a connection to a host with a trusted key: the key presented must
// be that key, byte for byte.
func verify(trusted HostKey) xssh.HostKeyCallback {
	return func(_ string, _ net.Addr, key xssh.PublicKey) error {
		got := HostKeyOf(trusted.Host, key)
		if got.Type != trusted.Type || got.Key != trusted.Key {
			return fmt.Errorf("%w: %s presented %s %s, trusted is %s %s", ErrHostKeyChanged, trusted.Host, got.Type, got.Fingerprint, trusted.Type, trusted.Fingerprint)
		}
		return nil
	}
}

// algorithmsFor are the host key algorithms to offer a host whose trusted key is of keyType, so it
// presents that key and not another it also has. An RSA key signs with SHA-2 first.
func algorithmsFor(keyType string) []string {
	if keyType == xssh.KeyAlgoRSA {
		return []string{xssh.KeyAlgoRSASHA512, xssh.KeyAlgoRSASHA256, xssh.KeyAlgoRSA}
	}
	return []string{keyType}
}

// probeAlgorithms are what the first connection to a host offers: plain keys, never certificates,
// Ed25519 first, so the key it presents is the one every later connection asks for again.
var probeAlgorithms = []string{
	xssh.KeyAlgoED25519,
	xssh.KeyAlgoECDSA256, xssh.KeyAlgoECDSA384, xssh.KeyAlgoECDSA521,
	xssh.KeyAlgoRSASHA512, xssh.KeyAlgoRSASHA256,
}
