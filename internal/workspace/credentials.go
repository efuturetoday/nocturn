package workspace

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/mail"
	"github.com/efuturetoday/nocturn/internal/mcp"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/secret"
)

// This file is how a consumer gets its credential, one way whichever consumer it is (an MCP server, a
// plugin's or a skill's declared credential) and whichever surface asks (`nocturn secret set`, a
// device): a value typed into the consumer's own shard or a reference there to an item
// of a source (both SetCredential), or, through the daemon, a secret of the permission tree chosen by its
// alias (Workspace.BindCredential), which may be an entry of nocturn's own vault made for it
// (Workspace.CreateVaultSecret). A consumer holds the reference; the value stays where it is kept.

// Credential is one credential a consumer needs: whose it is, where its value is kept and where it
// goes.
type Credential struct {
	// Ext is the extension that declares it, or mail.Dir for the mailbox.
	Ext string
	// Name is the credential's name in its declaration.
	Name string
	// Rel is the folder of its shard, relative to the workspace.
	Rel string
	// Key is the name the injector looks its value up under.
	Key string
	// Host is the one host it is sent to; "" for the mailbox, whose passwords ride no request.
	Host string
}

// ResolveCredential names the credential a target means, in the grammar `nocturn secret set` reads:
//
//	<extension>/<credential>   the credential an extension's declaration names
//	<extension>                the same, when it declares exactly one
//	mail/imap · mail/smtp      the mailbox, which has a folder but is not installed
//
// There is no kind in it: an extension is one installed thing whatever it carries, so naming its sort
// would only invite naming it wrongly.
func ResolveCredential(wsDir, target string) (Credential, error) {
	name, cred, _ := strings.Cut(target, "/")
	if !extension.ValidName(name) {
		return Credential{}, fmt.Errorf("target must be <extension>[/<credential>], got %q", target)
	}
	// The mailbox is not an extension — nothing installs it — but it holds credentials in a folder of
	// its own, so it answers to the same grammar. Without this the error message the mail tools print
	// ("seed it with: nocturn secret set mail/imap") would name a command that cannot work.
	if name == mail.Dir {
		switch cred {
		case "":
			return Credential{}, fmt.Errorf("the mailbox has two credentials — name one: %s, %s",
				mail.CredentialIMAP, mail.CredentialSMTP)
		case mail.CredentialIMAP, mail.CredentialSMTP:
			return Credential{Ext: mail.Dir, Name: cred, Rel: mail.Dir, Key: mail.Owner + "/" + cred}, nil
		default:
			return Credential{}, fmt.Errorf("the mailbox has no credential %q (it has: %s, %s)",
				cred, mail.CredentialIMAP, mail.CredentialSMTP)
		}
	}
	decl, values, err := DeclOf(wsDir, name)
	if err != nil {
		return Credential{}, err
	}
	keys, err := decl.Keys(extension.Owner(name), values)
	if err != nil {
		return Credential{}, fmt.Errorf("%s: %w", name, err)
	}
	if len(keys) == 0 {
		return Credential{}, fmt.Errorf("%s declares no credentials", name)
	}
	if cred == "" {
		if len(keys) > 1 {
			return Credential{}, fmt.Errorf("%s declares %d credentials — name one: %s",
				name, len(keys), strings.Join(slices.Sorted(maps.Keys(keys)), ", "))
		}
		for only := range keys {
			cred = only
		}
	}
	key, ok := keys[cred]
	if !ok {
		return Credential{}, fmt.Errorf("%s declares no credential %q (it has: %s)",
			name, cred, strings.Join(slices.Sorted(maps.Keys(keys)), ", "))
	}
	out := Credential{Ext: name, Name: cred, Rel: extension.Dir + "/" + name, Key: key}
	for _, c := range decl.Credentials {
		if c.Name == cred {
			out.Host, _ = decl.ResolveHostFor(c, values) // Keys resolved it already
		}
	}
	return out, nil
}

// CredentialValue is what a credential is set to: a value, or a reference to an item of a source
// (`<source>:<item>`, `vault:<name>` for nocturn's own vault). Exactly one of the two.
type CredentialValue struct {
	Value []byte
	Ref   *secret.Ref
}

// SetCredential sets the credential a target names (ResolveCredential) in its consumer's shard: a
// value, or a reference that its resolver follows at use. A value and a reference exclude each other,
// so setting one removes the other. It is the one writer of an extension's or the mailbox's
// credential: `nocturn secret set`, a device's plugin settings and a device's choice of a secret
// (Workspace.BindCredential) all come here. No error names the value.
func SetCredential(master *secret.Master, wsDir, wsName, target string, v CredentialValue) (Credential, error) {
	if (v.Ref == nil) == (len(v.Value) == 0) {
		return Credential{}, errors.New("a credential is set to a value or to a reference, one of the two")
	}
	c, err := ResolveCredential(wsDir, target)
	if err != nil {
		return Credential{}, err
	}
	if v.Ref != nil && c.Ext == mail.Dir {
		return Credential{}, errors.New("the mailbox's passwords are values, not references")
	}
	shard, err := openCredentialShard(master, wsDir, wsName, c.Rel)
	if err != nil {
		return Credential{}, err
	}
	refKey := c.Key + CredentialRefSuffix
	if v.Ref != nil {
		if err := shard.Set(refKey, []byte(v.Ref.String())); err != nil {
			return Credential{}, fmt.Errorf("store the reference of %q: %w", c.Key, err)
		}
		if err := shard.Delete(c.Key); err != nil {
			return Credential{}, fmt.Errorf("remove the old value of %q: %w", c.Key, err)
		}
		return c, nil
	}
	if err := shard.Set(c.Key, v.Value); err != nil {
		return Credential{}, fmt.Errorf("store %q: %w", c.Key, err)
	}
	if err := shard.Delete(refKey); err != nil {
		return Credential{}, fmt.Errorf("remove the old reference of %q: %w", c.Key, err)
	}
	return c, nil
}

// RemoveCredential removes the value and the reference of the credential a target names. Removing
// one that holds neither is not an error.
func RemoveCredential(master *secret.Master, wsDir, wsName, target string) (Credential, error) {
	c, err := ResolveCredential(wsDir, target)
	if err != nil {
		return Credential{}, err
	}
	shard, err := openCredentialShard(master, wsDir, wsName, c.Rel)
	if err != nil {
		return Credential{}, err
	}
	return c, forgetKey(shard, c.Key)
}

// openCredentialShard opens the shard of a folder of the workspace. It is created on first write.
func openCredentialShard(master *secret.Master, wsDir, wsName, rel string) (*secret.Vault, error) {
	if master == nil {
		return nil, errors.New("the vault is locked")
	}
	shard, err := secret.OpenShard(master, wsDir, wsName, rel)
	if err != nil {
		return nil, fmt.Errorf("open shard %s: %w", rel, err)
	}
	return shard, nil
}

// forgetKey removes a credential's value and its reference from its shard.
func forgetKey(shard *secret.Vault, key string) error {
	for _, k := range []string{key, key + CredentialRefSuffix} {
		if err := shard.Delete(k); err != nil {
			return fmt.Errorf("remove %q: %w", k, err)
		}
	}
	return nil
}

// SecretChoice is a secret a consumer can be given, as a picker lists it: its alias, its type, where
// its value is kept and the hosts it may go to. Never a value, a username or a note.
type SecretChoice struct {
	Alias string
	Type  string
	// Source is where the value is kept: SourceVault (nocturn's own vault), SourceExtension (an
	// extension's own shard, the vault partitioned by owner), else the name of the source it is an item
	// of.
	Source string
	// Owner is the extension whose shard keeps it, empty for any other secret.
	Owner string
	// Label is what a person calls it: what its extension calls a credential, a source item's own
	// name; empty for an entry of nocturn's vault, which has only its alias.
	Label        string
	Destinations []string
	// Warning is why nothing can use it, "" when it can be used.
	Warning string
}

// Where a choice's value is kept, besides a source's name.
const (
	SourceVault     = secret.VaultSourceName
	SourceExtension = "extension"
)

// SecretChoices lists the secrets a consumer can be given, by alias: the entries of nocturn's own
// vault, the items of the sources, and the credentials the extensions keep in their own shards, which
// are the vault partitioned by owner (ADR-20). An SSH key is not among them: it logs in with ssh_exec
// and rides no request.
func (w *Workspace) SecretChoices() []SecretChoice {
	set := w.named.cur.Load()
	out := []SecretChoice{}
	for _, alias := range sortedKeys(set.byAlias) {
		e := set.byAlias[alias]
		if !bindable(e) {
			continue
		}
		c := SecretChoice{Alias: alias, Type: e.kind, Label: e.label, Destinations: slices.Clone(e.node.Destinations), Warning: e.warning}
		if owner, ok := extOf(e); ok {
			c.Source, c.Owner = SourceExtension, owner
		} else if ref, err := secret.ParseRef(e.node.From); err == nil {
			c.Source = ref.Source
		}
		if c.Destinations == nil {
			c.Destinations = []string{}
		}
		out = append(out, c)
	}
	return out
}

// bindable reports whether a consumer may be given e: anything but an SSH key, which rides no request.
func bindable(e secretEntry) bool { return e.ssh == nil }

// extOf is the extension whose own credential e is.
func extOf(e secretEntry) (string, bool) {
	rest, ok := strings.CutPrefix(e.alias, aliasExt+"/")
	if !ok || e.binding == "" {
		return "", false
	}
	name, _, _ := strings.Cut(rest, "/")
	return name, true
}

// errLocked is why nothing is stored while the daemon runs without its passphrase.
var errLocked = errors.New("the vault is locked: the daemon runs without its passphrase, so it cannot store credentials")

// CreateVaultSecret puts a new entry into nocturn's own vault, as `nocturn secret set vault/<name>
// --host …` does (SetVaultSecret), and publishes its node at once, so it can be chosen. meta says
// where it may go (Destinations, at least one) and how: in a header, or as an SSH key that logs in as
// SSHUser at each destination (`--ssh-user`). A name the vault holds already is refused: a device
// makes a secret, it does not overwrite one it cannot see. No error names the value.
func (w *Workspace) CreateVaultSecret(name string, value []byte, meta VaultSecret) error {
	if w.sec.vault == nil {
		return errLocked
	}
	if len(value) > maxCredentialBytes {
		return fmt.Errorf("the value is longer than %d bytes", maxCredentialBytes)
	}
	hosts := meta.Destinations
	if len(hosts) == 0 {
		return errors.New("a secret needs at least one host it may be sent to")
	}
	w.settingsMu.Lock()
	defer w.settingsMu.Unlock()
	if w.sec.vault.Store().Exists(name) {
		return fmt.Errorf("a secret vault/%s exists already: choose it, or pick another name", name)
	}
	meta.Destinations = slices.Clone(hosts)
	if err := SetVaultSecret(w.dir, w.sec.vault, name, value, meta); err != nil {
		return err
	}
	// The resolution store is what a reference resolves through and what the leak scanner reads; the
	// next reload builds it again from the vault, which holds the entry now.
	w.sec.resolution.Set(name, value)
	w.named.rebuild()
	w.log.Info("a secret was added to the vault", "secret", aliasVault+"/"+name, "hosts", hosts, "ssh_user", meta.SSHUser)
	return nil
}

// BindCredential gives a consumer the secret of alias (ADR-28):
//
//   - an MCP server (consumer "<server>") connects with it: its mcp.json names the alias ("secret"),
//     replacing a token in its shard, and the server's own column gets Allow on the secret's node,
//     which is where a connection's secret is decided (never asked). A former secret's Allow goes.
//   - an extension's declared credential ("<extension>[/<credential>]") takes its value from it: its
//     shard points at the secret's item (PointCredential), as `nocturn secret set … --ref` does. Its
//     own node, Allow in its own column since it was installed, still decides whether it rides.
//
// The secret's destinations must include the host the consumer sends it to: a consumer could not use
// it anywhere else, and handing a password to a host it was not made for is what a destination exists
// to prevent. Such a choice is refused, as are an extension's own credential, an SSH key, a secret
// that cannot be used at all, and an OAuth credential. A running consumer has it after the next
// reload.
func (w *Workspace) BindCredential(consumer, alias string) error {
	e, err := w.named.choose(alias)
	if err != nil {
		return err
	}
	name, _, _ := strings.Cut(consumer, "/")
	if owner, ok := extOf(e); ok && owner == name {
		// Pointing a credential at one of its own extension would leave it pointing at itself, or at a
		// sibling it replaces: what an extension keeps for itself it sets itself.
		return fmt.Errorf("secret %q is %s's own; give %s a secret kept elsewhere", alias, owner, consumer)
	}
	w.settingsMu.Lock()
	defer w.settingsMu.Unlock()
	if srv, err := mcp.Read(w.ext.dir, name); err == nil {
		return w.bindServer(srv, alias)
	}
	c, err := ResolveCredential(w.dir, consumer)
	if err != nil {
		return err
	}
	if c.Ext == mail.Dir {
		return errors.New("the mailbox's passwords are values, not references")
	}
	if m, err := w.installedPlugin(c.Ext); err == nil && isOAuth(m, c.Name) {
		return fmt.Errorf("credential %s is stored by signing in (nocturn auth %s), not chosen", c.Name, c.Ext)
	}
	if !slices.Contains(e.node.Destinations, c.Host) {
		return notADestination(alias, e, c.Host)
	}
	ref, err := secret.ParseRef(e.node.From)
	if err != nil {
		return fmt.Errorf("secret %q names no item a credential can point at", alias)
	}
	if _, err := SetCredential(w.sec.master, w.dir, w.name, consumer, CredentialValue{Ref: &ref}); err != nil {
		return err
	}
	w.log.Info("a credential takes its value from a secret", "credential", c.Ext+"/"+c.Name, "secret", alias)
	return nil
}

// choose is the secret of alias, when a consumer may be given it.
func (s *secretNodes) choose(alias string) (secretEntry, error) {
	e, ok := s.cur.Load().byAlias[alias]
	switch {
	case !ok:
		return secretEntry{}, fmt.Errorf("no secret %q", alias)
	case !bindable(e):
		return secretEntry{}, fmt.Errorf("secret %q is an SSH key: it logs in with ssh_exec and rides no request", alias)
	case e.warning != "":
		return secretEntry{}, fmt.Errorf("secret %q cannot be used: %s", alias, e.warning)
	}
	return e, nil
}

// chooseFor is the secret of alias, when a connection to rawURL may be given it.
func (s *secretNodes) chooseFor(alias, rawURL string) (secretEntry, *url.URL, error) {
	e, err := s.choose(alias)
	if err != nil {
		return secretEntry{}, nil, err
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return secretEntry{}, nil, fmt.Errorf("the server's address does not parse: %w", err)
	}
	if !e.fits(u) {
		return secretEntry{}, nil, notADestination(alias, e, u.Host)
	}
	if e.query {
		return secretEntry{}, nil, fmt.Errorf("secret %q rides in the address of its own extension's requests, not in a connection's header", alias)
	}
	return e, u, nil
}

// bindServer makes srv connect with the secret of alias.
func (w *Workspace) bindServer(srv mcp.Server, alias string) error {
	_, u, err := w.named.chooseFor(alias, srv.URL)
	if err != nil {
		return err
	}
	old, err := mcp.SetSecret(w.ext.dir, srv.Name, alias)
	if err != nil {
		return err
	}
	if err := w.ext.grantConnectionSecret(mcp.Server{Name: srv.Name, Secret: alias}); err != nil {
		return err
	}
	if old.Secret != "" && old.Secret != alias {
		holder := permtree.Extension(srv.Name)
		node := permtree.GroupSecret + "/" + old.Secret
		if err := w.perms.change(func(rules []permtree.Rule) []permtree.Rule {
			return slices.DeleteFunc(rules, func(r permtree.Rule) bool { return r.Node == node && r.Holder == holder && r.Target == "" })
		}); err != nil {
			return fmt.Errorf("%s connects with %q, but its Allow on %q could not be taken back: %w", srv.Name, alias, old.Secret, err)
		}
	}
	// A token the server held in its shard is no longer its credential: one credential, one source.
	if old.Auth == mcp.AuthToken && w.sec.master != nil {
		if shard, err := secret.OpenShard(w.sec.master, w.dir, w.name, extension.Dir+"/"+srv.Name); err == nil {
			if err := forgetKey(shard, mcp.SecretName(srv.Name, u.Host)); err != nil {
				w.log.Warn("the token a server held could not be removed", "server", srv.Name, "err", err)
			}
		}
	}
	w.log.Info("an MCP server connects with a secret", "server", srv.Name, "secret", alias)
	return nil
}

// notADestination is the refusal of a secret for a host it may not go to.
func notADestination(alias string, e secretEntry, host string) error {
	if len(e.node.Destinations) == 0 {
		return fmt.Errorf("secret %q may go to no host, so it cannot be sent to %s", alias, host)
	}
	return fmt.Errorf("secret %q may go to %s, not to %s: choose a secret made for %s",
		alias, strings.Join(e.node.Destinations, ", "), host, host)
}
