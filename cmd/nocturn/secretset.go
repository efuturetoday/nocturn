package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// vaultTarget is the target prefix of an entry of nocturn's own vault: `secret set vault/<name>`.
const vaultTarget = "vault"

func cmdSecret(args []string) int {
	if len(args) == 0 {
		secretUsage(os.Stderr)
		return 2
	}
	switch args[0] {
	case "set":
		return cmdSecretSet(args[1:])
	case "rm":
		return cmdSecretRemove(args[1:])
	case "ls":
		return cmdSecretLs(args[1:])
	case "source":
		return cmdSecretSource(args[1:])
	case "help", "-h", "--help":
		secretUsage(os.Stdout)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "nocturn secret: unknown subcommand %q\n\n", args[0])
		secretUsage(os.Stderr)
		return 2
	}
}

func secretUsage(w io.Writer) {
	io.WriteString(w, `usage: nocturn secret set <target> [-w workspace]                 (value on stdin)
       nocturn secret set <extension>/<credential> --ref <source>:<item> [-w workspace]
       nocturn secret set vault/<name> --host <host> [--host …] [--header H] [--prefix P]   (value on stdin)
       nocturn secret set vault/<name> --ssh-user <user> --host <host> [--host …]    (private key on stdin)
       nocturn secret rm  <target> [-w workspace]
       nocturn secret ls          [-w workspace]
       nocturn secret source add|set|remove|show …   (nocturn secret source help)

  target names an installed extension, and optionally one of its credentials:
    <extension>/<credential>   the credential its declaration names
    <extension>                the same, when it declares exactly one
    mail/imap · mail/smtp      the mailbox, which has a folder but is not installed
    vault/<name>               an entry of nocturn's own vault: the node secret/vault/<name>,
                               usable with the hosts --host names (http_read … as: vault/<name>)
                               with --ssh-user an SSH key that logs in as that user at each
                               host (ssh_exec … as: vault/<name>)

--ref points an extension's credential at a source item instead of holding a copy of its value:
  nocturn secret set gmail/acct --ref bitwarden:<item id>

The value is read from stdin, so it never enters your shell history or the process list:
  printf %s "$TOKEN" | nocturn secret set gmail/acct -w main
`)
}

// hostsFlag collects a repeatable --host.
type hostsFlag []string

func (h *hostsFlag) String() string { return strings.Join(*h, ",") }

func (h *hostsFlag) Set(v string) error {
	for part := range strings.SplitSeq(v, ",") {
		if part = strings.TrimSpace(part); part != "" {
			*h = append(*h, part)
		}
	}
	return nil
}

func cmdSecretSet(args []string) int {
	fs := flag.NewFlagSet("secret set", flag.ContinueOnError)
	ws := workspaceFlag(fs)
	ref := fs.String("ref", "", "point an extension's credential at a source item (<source>:<item>) instead of a value")
	var hosts hostsFlag
	fs.Var(&hosts, "host", "vault/<name>: an exact host the secret may be sent to (repeatable)")
	header := fs.String("header", "", "vault/<name>: the header it rides in (default Authorization)")
	prefix := fs.String("prefix", "", "vault/<name>: what goes before the value (default \"Bearer \" with the default header)")
	sshUser := fs.String("ssh-user", "", "vault/<name>: the value is an SSH private key that logs in as this user at each --host (ssh_exec … as: vault/<name>)")
	fs.Usage = func() { secretUsage(os.Stderr) }
	pos, code, done := parseArgs(fs, args)
	if done {
		return code
	}
	if len(pos) != 1 {
		fs.Usage()
		return 2
	}
	var err error
	switch name, isVault := strings.CutPrefix(pos[0], vaultTarget+"/"); {
	case isVault && *ref != "":
		err = errors.New("--ref names a source item for an extension's credential, not for a vault entry")
	case isVault:
		err = runVaultSet(*ws, name, workspace.VaultSecret{Destinations: hosts, Header: *header, Prefix: *prefix, SSHUser: *sshUser})
	case len(hosts) > 0 || *header != "" || *prefix != "" || *sshUser != "":
		err = errors.New("--host, --header, --prefix and --ssh-user are for vault/<name>: an extension's credential goes where it declares")
	default:
		err = runSecretSet(*ws, pos[0], *ref)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "secret set:", err)
		return 1
	}
	return 0
}

func cmdSecretRemove(args []string) int {
	fs := flag.NewFlagSet("secret rm", flag.ContinueOnError)
	ws := workspaceFlag(fs)
	fs.Usage = func() { secretUsage(os.Stderr) }
	pos, code, done := parseArgs(fs, args)
	if done {
		return code
	}
	if len(pos) != 1 {
		fs.Usage()
		return 2
	}
	var err error
	if name, ok := strings.CutPrefix(pos[0], vaultTarget+"/"); ok {
		err = runVaultRemove(*ws, name)
	} else {
		err = runSecretRemove(*ws, pos[0])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "secret rm:", err)
		return 1
	}
	return 0
}

func cmdSecretLs(args []string) int {
	fs := flag.NewFlagSet("secret ls", flag.ContinueOnError)
	ws := workspaceFlag(fs)
	fs.Usage = usage(fs, "secret ls [-w workspace]", "List the credential names this workspace holds (names only, never values).")
	if code, done := parseFlags(fs, args); done {
		return code
	}
	names, err := listSecretNames(*ws)
	if err != nil {
		fmt.Fprintln(os.Stderr, "secret ls:", err)
		return 1
	}
	for _, n := range names {
		fmt.Println(n)
	}
	return 0
}

// listSecretNames returns every credential name resolvable in a workspace — the workspace vault plus
// each plugin/mcp shard — names ONLY (Store.Names never returns a value). A source's own credentials
// are not listed: they are how nocturn reaches the source (`secret source show` says which are set).
func listSecretNames(wsName string) ([]string, error) {
	master, err := openMaster()
	if err != nil {
		return nil, err
	}
	if master == nil {
		return nil, errors.New("set NOCTURN_MASTER_PASSPHRASE to read the vault")
	}
	wsDir := filepath.Join(wsRoot, wsName)
	vault, err := workspace.OpenVault(master, wsDir, wsName)
	if err != nil {
		return nil, err
	}
	res := secret.NewStore()
	vault.Store().CopyInto(res)
	secret.LoadShardsInto(res, master, wsDir, wsName, workspace.ExtensionDirs(), extension.ValidName, discardLog())
	// Hide the ".provider" sidecar records — they are resolved-OAuth wiring (endpoints, client id,
	// resource, scopes), not credentials the operator seeds or reasons about.
	var creds []string
	for _, n := range res.Names() {
		if !strings.HasSuffix(n, ".provider") && !strings.HasPrefix(n, workspace.SourceKeyPrefix) {
			creds = append(creds, n)
		}
	}
	return creds, nil
}

// runSecretSet seeds a static credential value into a plugin/mcp folder's encrypted secret shard,
// or, with ref, points it at a source item, through workspace.SetCredential: the one writer a
// device's plugin settings and its choice of a secret use too, so a seeded value always lands under
// exactly the key that gets injected.
//
// The value is read from stdin (never argv), so it can be piped from a password manager. It is sealed
// into <wsRoot>/<workspace>/<relPath>/secrets.enc under the folder-path-derived key + path-bound AAD —
// exactly the shard the daemon reads at startup (LoadShardsInto). A value and a reference exclude
// each other: setting one removes the other.
func runSecretSet(wsName, target, ref string) error {
	master, err := openMaster()
	if err != nil {
		return fmt.Errorf("unlock vault: %w", err)
	}
	if master == nil {
		return errors.New("set NOCTURN_MASTER_PASSPHRASE to unlock the vault before seeding a secret")
	}
	wsDir := filepath.Join(wsRoot, wsName)
	var v workspace.CredentialValue
	if ref != "" {
		parsed, err := secret.ParseRef(ref)
		if err != nil {
			return err
		}
		v.Ref = &parsed
	} else if v.Value, err = readValueFromStdin(); err != nil {
		return err
	}
	cred, err := workspace.SetCredential(master, wsDir, wsName, target, v)
	if err != nil {
		return err
	}
	if ref != "" {
		fmt.Printf("%s in workspace %q now points at %s\n", cred.Key, wsName, ref)
		return nil
	}
	fmt.Printf("stored %s in workspace %q\n", cred.Key, wsName)
	return nil
}

// readValueFromStdin reads a secret's value off stdin, never argv.
func readValueFromStdin() ([]byte, error) {
	value, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read value from stdin: %w", err)
	}
	value = bytes.TrimRight(value, "\r\n")
	if len(value) == 0 {
		return nil, errors.New("empty secret value on stdin (pipe the value in, e.g. `printf %s $TOKEN | nocturn secret set ...`)")
	}
	return value, nil
}

// runSecretRemove deletes a seeded credential (and a reference) from its extension's shard. It is the
// counterpart of runSecretSet and resolves the same target, so a value can always be revoked by the
// name it was stored under — a credential channel that only ever grows is one nobody can take back.
func runSecretRemove(wsName, target string) error {
	master, err := openMaster()
	if err != nil {
		return fmt.Errorf("unlock vault: %w", err)
	}
	if master == nil {
		return errors.New("set NOCTURN_MASTER_PASSPHRASE to unlock the vault before removing a secret")
	}
	cred, err := workspace.RemoveCredential(master, filepath.Join(wsRoot, wsName), wsName, target)
	if err != nil {
		return err
	}
	fmt.Printf("removed %s from workspace %q\n", cred.Key, wsName)
	return nil
}

// runVaultSet puts an entry into nocturn's own vault, with the hosts its node may send it to.
func runVaultSet(wsName, name string, meta workspace.VaultSecret) error {
	vault, wsDir, err := openWorkspaceVault(wsName)
	if err != nil {
		return err
	}
	value, err := readValueFromStdin()
	if err != nil {
		return err
	}
	if meta.SSHUser != "" {
		value = append(value, '\n') // a key file ends in a newline, which reading stdin trimmed
	}
	if err := workspace.SetVaultSecret(wsDir, vault, name, value, meta); err != nil {
		return err
	}
	if len(meta.Destinations) == 0 {
		fmt.Printf("stored vault/%s in workspace %q; it has no --host, so nothing can use it yet\n", name, wsName)
		return nil
	}
	fmt.Printf("stored vault/%s in workspace %q, for %s\n", name, wsName, strings.Join(meta.Destinations, ", "))
	return nil
}

// runVaultRemove takes an entry out of nocturn's own vault, and the rules on its node.
func runVaultRemove(wsName, name string) error {
	vault, wsDir, err := openWorkspaceVault(wsName)
	if err != nil {
		return err
	}
	if err := workspace.RemoveVaultSecret(wsDir, vault, name); err != nil {
		return err
	}
	fmt.Printf("removed vault/%s from workspace %q\n", name, wsName)
	return nil
}

// openWorkspaceVault opens a workspace's own vault with the master passphrase.
func openWorkspaceVault(wsName string) (*secret.Vault, string, error) {
	master, err := openMaster()
	if err != nil {
		return nil, "", fmt.Errorf("unlock vault: %w", err)
	}
	if master == nil {
		return nil, "", errors.New("set NOCTURN_MASTER_PASSPHRASE to unlock the vault")
	}
	wsDir := filepath.Join(wsRoot, wsName)
	vault, err := workspace.OpenVault(master, wsDir, wsName)
	if err != nil {
		return nil, "", err
	}
	return vault, wsDir, nil
}
