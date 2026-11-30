package workspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/efuturetoday/nocturn/internal/form"
	"github.com/efuturetoday/nocturn/internal/fsutil"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/secret/provider"
	"github.com/efuturetoday/nocturn/internal/ssh"
)

// This file is what a workspace's secrets are configured with, on disk: the sources nocturn mirrors
// into the permission tree (secrets.json, written by `nocturn secret source`), the destinations of
// the entries of nocturn's own vault (the same file, `nocturn secret set vault/<name>`), and the
// aliases the mirrored items were given (secret-aliases.json, written by whoever syncs). Values are
// never in either file: a source's credentials, and every vault entry, live in the workspace vault.
// What a source of each kind is configured with is its provider's (internal/secret/provider). The
// runtime half is secretnodes.go.

const (
	// secretsFile is the owner's configuration of the workspace's secrets.
	secretsFile = "secrets.json"
	// aliasesFile is the alias each mirrored item got, so its node keeps its name across syncs.
	aliasesFile = "secret-aliases.json"

	// secretsVersion 2 keeps a source's settings under "settings", as its provider names them; 1 had a
	// Bitwarden source's url, collection and organization beside its name, and is read still.
	secretsVersion = 2

	// defaultSecretSync is how often a source is synced when its configuration does not say.
	defaultSecretSync = 5 * time.Minute
	// minSecretSync keeps a source from being asked more often than a person could change it.
	minSecretSync = 30 * time.Second
)

// sourceNameRe is a source's name: the prefix of its items' references ("<name>:<item>", which
// secret.ParseRef reads) and the key its credentials and aliases are kept under.
var sourceNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// ValidSourceName reports whether name can name a secret source: lower-case letters, digits and
// hyphens, at most 32, and not "vault" or "ext", which name nocturn's own vault and the extensions'
// credentials.
func ValidSourceName(name string) bool {
	return sourceNameRe.MatchString(name) && name != secret.VaultSourceName && name != aliasExt
}

// DefaultSourceName is the name a source of a type is offered when the owner names none: made of the
// settings its provider names (NameFrom), a URL by its host's first label, "vault-home" for a
// Vaultwarden at https://vault.example.org and its collection "Home". It may be taken already; the
// caller says so rather than pick another.
func DefaultSourceName(typ string, settings map[string]string) string {
	p, ok := provider.Lookup(typ)
	if !ok {
		return "source"
	}
	var name string
	for _, key := range p.NameFrom {
		v := strings.TrimSpace(settings[key])
		if v == "" {
			continue
		}
		if p.Settings.Properties[key].Format == form.FormatURI {
			v = hostLabel(v)
		}
		if part := slug(v); part != name {
			name = strings.TrimPrefix(name+"-"+part, "-")
		}
	}
	if len(name) > 32 {
		name = strings.TrimRight(name[:32], "-")
	}
	if !ValidSourceName(name) {
		return "source"
	}
	return name
}

// hostLabel is a URL's host's first label, or the whole host when it is an address.
func hostLabel(rawURL string) string {
	host := rawURL
	if u, err := url.Parse(rawURL); err == nil && u.Hostname() != "" {
		host = u.Hostname()
	}
	if net.ParseIP(host) != nil {
		return host
	}
	label, _, _ := strings.Cut(host, ".")
	return label
}

// SourceChange is what adding a source may do to one of the same name, said by whoever adds it.
type SourceChange int

const (
	// AddSource adds a source under a name no source has, and refuses one that is configured: a
	// default name that happens to be taken must not replace a source's credentials unasked.
	AddSource SourceChange = iota
	// ReplaceSource replaces the settings and credentials of the configured source of that name, and
	// refuses a name nothing is configured under. Its items keep their aliases and rules.
	ReplaceSource
)

// SourceKeyPrefix starts the vault entries a source's credentials live under, beside each other so
// the leak scanner knows each one on its own. It keeps them out of the vault's own nodes: they are how
// nocturn reaches a source, not secrets anything may use.
const SourceKeyPrefix = "source:"

// SecretSource is one source the workspace mirrors into its permission tree. Nothing in it is
// secret; its credentials are in the vault (SourceCredentials).
type SecretSource struct {
	// Name is the owner's name for it (ValidSourceName), unique in the workspace: the reference prefix
	// of its items ("<name>:<item>") and the key of its credentials and aliases. A workspace configured
	// before sources had names has one named "bitwarden".
	Name string `json:"name"`
	// Type is its provider's (internal/secret/provider): "bitwarden".
	Type string `json:"type"`
	// Settings are its values of its provider's settings form, by property name; a setting left empty
	// is absent.
	Settings map[string]string `json:"settings,omitempty"`
	// Sync is how often the source is synced ("5m"); empty is defaultSecretSync.
	Sync string `json:"sync,omitempty"`
}

// UnmarshalJSON reads a source as secrets.json keeps it, and as version 1 kept a Bitwarden source:
// its url, collection and organization beside its name, which become its settings.
func (s *SecretSource) UnmarshalJSON(data []byte) error {
	type plain SecretSource
	var v struct {
		plain
		URL          string `json:"url"`
		Collection   string `json:"collection"`
		Organization string `json:"organization"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*s = SecretSource(v.plain)
	for key, val := range map[string]string{"url": v.URL, "collection": v.Collection, "organization": v.Organization} {
		if val == "" || s.Settings[key] != "" {
			continue
		}
		if s.Settings == nil {
			s.Settings = map[string]string{}
		}
		s.Settings[key] = val
	}
	return nil
}

// equal reports whether two sources are configured alike.
func (s SecretSource) equal(o SecretSource) bool {
	return s.Name == o.Name && s.Type == o.Type && s.Sync == o.Sync && maps.Equal(s.Settings, o.Settings)
}

// normalized is s with its settings trimmed and the empty ones dropped.
func (s SecretSource) normalized() SecretSource {
	out := s
	out.Name, out.Sync = strings.TrimSpace(s.Name), strings.TrimSpace(s.Sync)
	out.Settings = map[string]string{}
	for k, v := range s.Settings {
		if v = strings.TrimSpace(v); v != "" {
			out.Settings[k] = v
		}
	}
	return out
}

// SourceCredentials are what logs nocturn into a source, by its provider's credential names. They are
// written into the workspace vault, each its own entry, and never read back out of it by anything but
// the source's own login.
type SourceCredentials map[string]string

// VaultSecret is what the owner says about an entry of nocturn's own vault that the value cannot: where
// it may be sent and in which header.
type VaultSecret struct {
	// Destinations are the exact hosts the entry may be sent to; none makes its node unusable.
	Destinations []string `json:"destinations,omitempty"`
	// Header is the header it rides in, "Authorization" when empty.
	Header string `json:"header,omitempty"`
	// Prefix goes before the value, "Bearer " when Header is empty too.
	Prefix string `json:"prefix,omitempty"`
	// SSHUser makes the entry an SSH key (a private key, unencrypted inside the encrypted vault) that
	// logs in as this user at each destination, used by ssh_exec and never in a request.
	SSHUser string `json:"sshUser,omitempty"`
}

// secretsConfig is secrets.json.
type secretsConfig struct {
	Version int                    `json:"version"`
	Sources []SecretSource         `json:"sources,omitempty"`
	Vault   map[string]VaultSecret `json:"vault,omitempty"`
}

// secretAliases is secret-aliases.json: by source name, the alias of each item id.
type secretAliases struct {
	Version int                          `json:"version"`
	Aliases map[string]map[string]string `json:"aliases"`
}

// vaultNameRe is an entry of nocturn's own vault that becomes a node: secret/vault/<name>.
var vaultNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// ValidVaultSecretName reports whether name can be an entry of nocturn's own vault with a node.
func ValidVaultSecretName(name string) bool { return vaultNameRe.MatchString(name) }

func readSecretsConfig(wsDir string) (secretsConfig, error) {
	var c secretsConfig
	if err := readJSONFile(filepath.Join(wsDir, secretsFile), &c); err != nil {
		return secretsConfig{}, err
	}
	if c.Version != 0 && c.Version != 1 && c.Version != secretsVersion {
		return secretsConfig{}, fmt.Errorf("%s: unsupported version %d", secretsFile, c.Version)
	}
	return c, nil
}

func writeSecretsConfig(wsDir string, c secretsConfig) error {
	c.Version = secretsVersion
	return writeJSONFile(filepath.Join(wsDir, secretsFile), c)
}

func readSecretAliases(wsDir string) (secretAliases, error) {
	a := secretAliases{Aliases: map[string]map[string]string{}}
	if err := readJSONFile(filepath.Join(wsDir, aliasesFile), &a); err != nil {
		return secretAliases{}, err
	}
	if a.Aliases == nil {
		a.Aliases = map[string]map[string]string{}
	}
	return a, nil
}

func writeSecretAliases(wsDir string, a secretAliases) error {
	a.Version = secretsVersion
	return writeJSONFile(filepath.Join(wsDir, aliasesFile), a)
}

// readJSONFile decodes path into v; a missing file leaves v as it is.
func readJSONFile(path string, v any) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return nil
}

func writeJSONFile(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(path, append(data, '\n'), 0o600)
}

// syncEvery is how often s is synced.
func (s SecretSource) syncEvery() time.Duration {
	d, err := time.ParseDuration(s.Sync)
	switch {
	case s.Sync == "" || err != nil:
		return defaultSecretSync
	case d < minSecretSync:
		return minSecretSync
	default:
		return d
	}
}

// validate refuses a source its provider would not take, and names the provider.
func (s SecretSource) validate() (provider.Provider, error) {
	p, ok := provider.Lookup(s.Type)
	if !ok {
		return provider.Provider{}, fmt.Errorf("unknown source type %q (there are: %s)", s.Type, strings.Join(provider.Types(), ", "))
	}
	if !ValidSourceName(s.Name) {
		return p, fmt.Errorf("source name %q: want lower-case letters, digits and '-', at most 32, not %q or %q",
			s.Name, secret.VaultSourceName, aliasExt)
	}
	if err := p.CheckSettings(s.Settings); err != nil {
		return p, fmt.Errorf("source %q: %w", s.Name, err)
	}
	if s.Sync != "" {
		if _, err := time.ParseDuration(s.Sync); err != nil {
			return p, fmt.Errorf("source %q: sync %q: %w", s.Name, s.Sync, err)
		}
	}
	return p, nil
}

func sourceKey(name, field string) string { return SourceKeyPrefix + name + "/" + field }

// sourceKeys names every vault entry a source's credentials are kept under, whatever its provider
// declares now.
func sourceKeys(vault *secret.Vault, name string) []string {
	prefix := sourceKey(name, "")
	return slices.DeleteFunc(vault.Store().Names(), func(k string) bool { return !strings.HasPrefix(k, prefix) })
}

// OpenVault opens a workspace's own vault, for a command that changes it beside the daemon. The
// daemon reads it again on its next reload.
func OpenVault(master *secret.Master, wsDir, wsName string) (*secret.Vault, error) {
	if master == nil {
		return nil, errors.New("the vault is locked")
	}
	return secret.OpenVault(filepath.Join(wsDir, vaultFile), master.WorkspaceKey(wsName))
}

// AddSecretSource configures a source: its settings into secrets.json and the account's credentials
// into the vault, under its name. change says whether that name is new (AddSource) or the one of a
// configured source whose settings and credentials are replaced (ReplaceSource); the other case is
// refused before anything is written. A running daemon unlocks it within a minute; the daemon's own
// add (Workspace.AddSecretSource) takes these same steps and syncs at once.
func AddSecretSource(wsDir string, vault *secret.Vault, src SecretSource, creds SourceCredentials, change SourceChange) error {
	if vault == nil {
		return errors.New("the vault is locked")
	}
	src = src.normalized()
	p, err := src.validate()
	if err != nil {
		return err
	}
	if err := p.CheckCredentials(creds); err != nil {
		return err
	}
	cfg, err := readSecretsConfig(wsDir)
	if err != nil {
		return err
	}
	exists := slices.ContainsFunc(cfg.Sources, func(s SecretSource) bool { return s.Name == src.Name })
	switch {
	case change == AddSource && exists:
		return fmt.Errorf("a source named %q is configured already: replace it, or give the new one another name", src.Name)
	case change == ReplaceSource && !exists:
		return fmt.Errorf("no secret source %q to replace", src.Name)
	case change != AddSource && change != ReplaceSource:
		return fmt.Errorf("unknown source change %d", change)
	}
	// A replaced source of another provider leaves no credential of the old one behind.
	for _, key := range sourceKeys(vault, src.Name) {
		if _, ok := creds[strings.TrimPrefix(key, sourceKey(src.Name, ""))]; !ok {
			if err := vault.Delete(key); err != nil {
				return err
			}
		}
	}
	for _, field := range p.CredentialNames() {
		if err := vault.Set(sourceKey(src.Name, field), []byte(creds[field])); err != nil {
			return fmt.Errorf("store the source's %s: %w", field, err)
		}
	}
	if i := slices.IndexFunc(cfg.Sources, func(s SecretSource) bool { return s.Name == src.Name }); i >= 0 {
		cfg.Sources[i] = src // in its place: the list is in the order the sources were added
	} else {
		cfg.Sources = append(cfg.Sources, src)
	}
	return writeSecretsConfig(wsDir, cfg)
}

// RemoveSecretSource forgets a source: its settings, its credentials in the vault, every rule on its
// items' nodes and then the aliases they had. Removing one that is not configured is not an error,
// and the other sources keep everything. A running daemon does the same with
// Workspace.RemoveSecretSource.
//
// The rules go before the aliases: an alias freed while a rule on it stayed would be given to the next
// item of that name, from any source, and the rule with it. If the rules cannot be dropped, the aliases
// stay taken and the removal can be run again.
func RemoveSecretSource(wsDir string, vault *secret.Vault, name string) error {
	nodes, err := unconfigureSource(wsDir, vault, name)
	if err != nil {
		return err
	}
	if err := dropSecretRules(wsDir, nodes); err != nil {
		return err
	}
	return forgetSourceAliases(wsDir, name)
}

// unconfigureSource takes a source out of secrets.json and its credentials out of the vault, and
// names the nodes its items had, whose rules go with it.
func unconfigureSource(wsDir string, vault *secret.Vault, name string) ([]string, error) {
	if vault == nil {
		return nil, errors.New("the vault is locked")
	}
	cfg, err := readSecretsConfig(wsDir)
	if err != nil {
		return nil, err
	}
	cfg.Sources = slices.DeleteFunc(cfg.Sources, func(s SecretSource) bool { return s.Name == name })
	if err := writeSecretsConfig(wsDir, cfg); err != nil {
		return nil, err
	}
	for _, key := range sourceKeys(vault, name) {
		if err := vault.Delete(key); err != nil {
			return nil, err
		}
	}
	aliases, err := readSecretAliases(wsDir)
	if err != nil {
		return nil, err
	}
	var nodes []string
	for _, alias := range aliases.Aliases[name] {
		nodes = append(nodes, permtree.GroupSecret+"/"+alias)
	}
	return nodes, nil
}

// forgetSourceAliases drops the aliases a source's items had.
func forgetSourceAliases(wsDir, name string) error {
	aliases, err := readSecretAliases(wsDir)
	if err != nil {
		return err
	}
	if _, ok := aliases.Aliases[name]; !ok {
		return nil
	}
	delete(aliases.Aliases, name)
	return writeSecretAliases(wsDir, aliases)
}

// SourceStatus is a configured source as a command shows it: its settings and which of its
// credentials the vault holds, never their values.
type SourceStatus struct {
	SecretSource
	SyncEvery time.Duration
	// Stored names the credentials the vault holds; a source missing one cannot unlock.
	Stored []string
	// Aliases is how many of its items have a node's name.
	Aliases int
}

// Complete reports whether the vault holds every credential the source's provider needs to unlock it.
func (s SourceStatus) Complete() bool {
	p, ok := provider.Lookup(s.Type)
	return ok && len(s.Stored) == len(p.CredentialNames())
}

// SecretSources lists the configured sources. vault may be nil (locked): nothing is then known
// about the credentials.
func SecretSources(wsDir string, vault *secret.Vault) ([]SourceStatus, error) {
	cfg, err := readSecretsConfig(wsDir)
	if err != nil {
		return nil, err
	}
	aliases, err := readSecretAliases(wsDir)
	if err != nil {
		return nil, err
	}
	var out []SourceStatus
	for _, s := range cfg.Sources {
		st := SourceStatus{SecretSource: s, SyncEvery: s.syncEvery(), Aliases: len(aliases.Aliases[s.Name])}
		if p, ok := provider.Lookup(s.Type); ok && vault != nil {
			for _, field := range p.CredentialNames() {
				if vault.Store().Exists(sourceKey(s.Name, field)) {
					st.Stored = append(st.Stored, field)
				}
			}
		}
		out = append(out, st)
	}
	return out, nil
}

// SetVaultSecret puts an entry into nocturn's own vault with what its node needs: the exact hosts
// it may go to and its header. It becomes secret/vault/<name>.
func SetVaultSecret(wsDir string, vault *secret.Vault, name string, value []byte, meta VaultSecret) error {
	if !ValidVaultSecretName(name) {
		return fmt.Errorf("vault secret %q: want lower-case letters, digits, '.', '_' and '-'", name)
	}
	for _, d := range meta.Destinations {
		if d == "" || strings.ContainsAny(d, "*?[/ ") {
			return fmt.Errorf("destination %q is not one exact host", d)
		}
	}
	if meta.Header != "" && !secret.ValidHeaderName(meta.Header) {
		return fmt.Errorf("header %q is not a header a secret may ride in", meta.Header)
	}
	if len(value) == 0 {
		return errors.New("an empty value")
	}
	if meta.SSHUser != "" {
		if meta.Header != "" || meta.Prefix != "" {
			return errors.New("an SSH key rides no header")
		}
		hosts, err := ssh.CheckStored(meta.SSHUser, meta.Destinations, value)
		if err != nil {
			return err
		}
		meta.Destinations = hosts
	}
	cfg, err := readSecretsConfig(wsDir)
	if err != nil {
		return err
	}
	if err := vault.Set(name, value); err != nil {
		return err
	}
	if cfg.Vault == nil {
		cfg.Vault = map[string]VaultSecret{}
	}
	for i, d := range meta.Destinations {
		meta.Destinations[i] = strings.ToLower(d)
	}
	cfg.Vault[name] = meta
	return writeSecretsConfig(wsDir, cfg)
}

// RemoveVaultSecret takes an entry out of nocturn's own vault, with what was said about it and every
// rule on its node.
func RemoveVaultSecret(wsDir string, vault *secret.Vault, name string) error {
	if !ValidVaultSecretName(name) {
		return fmt.Errorf("vault secret %q: not a name a vault entry has", name)
	}
	if err := vault.Delete(name); err != nil {
		return err
	}
	cfg, err := readSecretsConfig(wsDir)
	if err != nil {
		return err
	}
	delete(cfg.Vault, name)
	if err := writeSecretsConfig(wsDir, cfg); err != nil {
		return err
	}
	return dropSecretRules(wsDir, []string{vaultNode(name)})
}

// VaultSecrets lists the entries of nocturn's own vault that have a node, with what was said about
// each. Names only, never values.
func VaultSecrets(wsDir string, vault *secret.Vault) (map[string]VaultSecret, error) {
	cfg, err := readSecretsConfig(wsDir)
	if err != nil {
		return nil, err
	}
	out := map[string]VaultSecret{}
	for _, name := range vault.Store().Names() {
		if ValidVaultSecretName(name) {
			out[name] = cfg.Vault[name]
		}
	}
	return out, nil
}

// dropSecretRules removes every stored rule on the given secret nodes from wsDir's permissions.json,
// for a command beside the daemon (which reads the file again at its next change or reload). A file
// that cannot be read is left alone, and says so.
func dropSecretRules(wsDir string, nodes []string) error {
	if len(nodes) == 0 {
		return nil
	}
	path := filepath.Join(wsDir, permissionsFile)
	rules, err := readRules(path)
	if err != nil {
		return fmt.Errorf("%s cannot be read, its rules on the secret are left: %w", permissionsFile, err)
	}
	n := len(rules)
	rules = slices.DeleteFunc(rules, func(r permtree.Rule) bool { return slices.Contains(nodes, r.Node) })
	if len(rules) == n {
		return nil
	}
	return writeRules(path, rules)
}

// sortedKeys is m's keys, sorted.
func sortedKeys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }
