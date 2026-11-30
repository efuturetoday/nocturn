package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/secret/provider"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// cmdSecretSource configures the sources a workspace mirrors into its permission tree: `nocturn
// secret source add|set|remove|show`.
func cmdSecretSource(args []string) int {
	if len(args) == 0 {
		secretSourceUsage(os.Stderr)
		return 2
	}
	switch args[0] {
	case "add":
		return cmdSecretSourceAdd(args[1:])
	case "set":
		return cmdSecretSourceSet(args[1:])
	case "remove", "rm":
		return cmdSecretSourceRemove(args[1:])
	case "show", "ls":
		return cmdSecretSourceShow(args[1:])
	case "help", "-h", "--help":
		secretSourceUsage(os.Stdout)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "nocturn secret source: unknown subcommand %q\n\n", args[0])
		secretSourceUsage(os.Stderr)
		return 2
	}
}

func secretSourceUsage(w io.Writer) {
	fmt.Fprintf(w, `usage: nocturn secret source add TYPE [--SETTING VALUE …] [--name NAME] [--replace] [--sync 5m] [-w workspace]
       nocturn secret source set NAME [--name NEW] [--SETTING VALUE …] [--sync 5m] [-w workspace]
       nocturn secret source remove NAME [-w workspace]
       nocturn secret source show [-w workspace]

A source is one password store a workspace mirrors into its permission tree, of a TYPE:
%s
A workspace may have several sources, each with a name of its own: lower-case letters, digits and
'-', at most 32. Without --name it is made of the settings the type names ("vault-home" for a
Vaultwarden at https://vault.example.org and its collection Home). add refuses a name that is
taken; --replace replaces the settings and credentials of the source of that name instead, and
its items keep their aliases and rules. A source added before sources had names is named "bitwarden".

set edits a source without its credentials, which stay in the vault: --name renames it (its
aliases, the rules on its items and the credentials that reference them follow), and a setting
("" clears it) or --sync changes what it reads and how often. A setting the credentials were
issued for (a Vaultwarden's --url) needs them again: add --replace.

add reads the type's credentials from stdin, one per line in the order listed above, never from
the command line. On a terminal it asks for each; otherwise pipe them in:
  printf '%%s\n' "$CLIENT_ID" "$CLIENT_SECRET" "$EMAIL" "$MASTER_PASSWORD" | \
    nocturn secret source add bitwarden --name vault-home --url https://vault.example --collection nocturn

They are stored in the workspace's vault. The daemon unlocks the source when it starts (a running
one within a minute), mirrors every item into the permission tree as secret/<alias>, and syncs
again every --sync (default 5m). An alias is unique across the sources: an item named like another
source's gets the source's name after it ("router-office"). remove forgets the source, its
credentials and every rule on its items; the other sources keep theirs.
`, providerHelp())
}

// providerHelp lists each source type with its settings and its credentials, as its provider declares
// them.
func providerHelp() string {
	var b strings.Builder
	for _, p := range provider.All() {
		fmt.Fprintf(&b, "  %s (%s): %s\n", p.Type, p.Title, p.Description)
		for _, name := range p.Settings.Ordered() {
			req := ""
			if p.Settings.IsRequired(name) {
				req = ", required"
			}
			fmt.Fprintf(&b, "    --%s  %s%s\n", name, p.Settings.Properties[name].Title, req)
		}
		var creds []string
		for _, name := range p.CredentialNames() {
			creds = append(creds, credentialLabel(p, name))
		}
		fmt.Fprintf(&b, "    credentials on stdin: %s\n", strings.Join(creds, ", "))
	}
	return b.String()
}

// settingFlags registers a flag for every setting any provider declares; set collects those given.
func settingFlags(fs *flag.FlagSet) map[string]string {
	set := map[string]string{}
	seen := map[string]bool{}
	for _, p := range provider.All() {
		for _, name := range p.Settings.Ordered() {
			if seen[name] {
				continue
			}
			seen[name] = true
			fs.Func(name, p.Settings.Properties[name].Title+" ("+p.Type+")", func(v string) error { set[name] = v; return nil })
		}
	}
	return set
}

func cmdSecretSourceAdd(args []string) int {
	fs := flag.NewFlagSet("secret source add", flag.ContinueOnError)
	ws := workspaceFlag(fs)
	name := fs.String("name", "", "the source's name in this workspace (default: made of its settings)")
	replace := fs.Bool("replace", false, "replace the settings and credentials of the source of that name")
	sync := fs.String("sync", "", "how often to sync (default 5m)")
	settings := settingFlags(fs)
	fs.Usage = func() { secretSourceUsage(os.Stderr) }
	pos, code, done := parseArgs(fs, args)
	if done {
		return code
	}
	if len(pos) != 1 {
		fs.Usage()
		return 2
	}
	src := workspace.SecretSource{Name: *name, Type: pos[0], Settings: settings, Sync: *sync}
	if src.Name == "" {
		src.Name = workspace.DefaultSourceName(src.Type, src.Settings)
	}
	change := workspace.AddSource
	if *replace {
		change = workspace.ReplaceSource
	}
	if err := runSecretSourceAdd(*ws, src, change, os.Stdin); err != nil {
		fmt.Fprintln(os.Stderr, "secret source add:", err)
		return 1
	}
	return 0
}

// runSecretSourceAdd reads the source's credentials from in and stores the source.
func runSecretSourceAdd(wsName string, src workspace.SecretSource, change workspace.SourceChange, in *os.File) error {
	p, ok := provider.Lookup(src.Type)
	if !ok {
		return fmt.Errorf("unknown source type %q (there are: %s)", src.Type, strings.Join(provider.Types(), ", "))
	}
	vault, wsDir, err := openWorkspaceVault(wsName)
	if err != nil {
		return err
	}
	creds, err := readSourceCredentials(p, in, isTerminalFile(in))
	if err != nil {
		return err
	}
	if err := workspace.AddSecretSource(wsDir, vault, src, creds, change); err != nil {
		return err
	}
	verb := "added to"
	if change == workspace.ReplaceSource {
		verb = "replaced in"
	}
	fmt.Printf("source %s %s workspace %q: the daemon unlocks it when it starts, or within a minute if it runs\n", src.Name, verb, wsName)
	return nil
}

// readSourceCredentials reads a provider's credentials, one per line in its order, prompting on stderr
// when in is a terminal.
func readSourceCredentials(p provider.Provider, in io.Reader, prompt bool) (workspace.SourceCredentials, error) {
	r := bufio.NewReader(io.LimitReader(in, 1<<16))
	names := p.CredentialNames()
	c := workspace.SourceCredentials{}
	for _, name := range names {
		label := credentialLabel(p, name)
		if prompt {
			fmt.Fprintf(os.Stderr, "%s: ", label)
		}
		line, err := r.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("read the %s: %w", label, err)
		}
		if c[name] = strings.TrimRight(line, "\r\n"); c[name] == "" {
			return nil, fmt.Errorf("no %s on stdin (%d lines: %s)", label, len(names), strings.Join(names, ", "))
		}
	}
	return c, nil
}

// credentialLabel is what a credential is called when it is asked for.
func credentialLabel(p provider.Provider, name string) string {
	if t := p.Credentials.Properties[name].Title; t != "" {
		return t
	}
	return name
}

func cmdSecretSourceSet(args []string) int {
	fs := flag.NewFlagSet("secret source set", flag.ContinueOnError)
	ws := workspaceFlag(fs)
	var edit workspace.SourceEdit
	fs.Func("name", "a new name for the source", func(v string) error { edit.Name = &v; return nil })
	fs.Func("sync", "how often to sync", func(v string) error { edit.Sync = &v; return nil })
	edit.Settings = settingFlags(fs)
	fs.Usage = func() { secretSourceUsage(os.Stderr) }
	pos, code, done := parseArgs(fs, args)
	if done {
		return code
	}
	if len(pos) != 1 {
		fs.Usage()
		return 2
	}
	master, err := openMaster()
	if err == nil && master == nil {
		err = errors.New("set NOCTURN_MASTER_PASSPHRASE to unlock the vault")
	}
	var now string
	if err == nil {
		var vault *secret.Vault
		wsDir := filepath.Join(wsRoot, *ws)
		if vault, err = workspace.OpenVault(master, wsDir, *ws); err == nil {
			now, err = workspace.UpdateSecretSource(wsDir, *ws, master, vault, pos[0], edit)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "secret source set:", err)
		return 1
	}
	fmt.Printf("source %s set in workspace %q: the daemon opens it afresh within a minute\n", now, *ws)
	return 0
}

func cmdSecretSourceRemove(args []string) int {
	fs := flag.NewFlagSet("secret source remove", flag.ContinueOnError)
	ws := workspaceFlag(fs)
	fs.Usage = func() { secretSourceUsage(os.Stderr) }
	pos, code, done := parseArgs(fs, args)
	if done {
		return code
	}
	if len(pos) != 1 {
		fs.Usage()
		return 2
	}
	vault, wsDir, err := openWorkspaceVault(*ws)
	if err == nil {
		err = workspace.RemoveSecretSource(wsDir, vault, pos[0])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "secret source remove:", err)
		return 1
	}
	fmt.Printf("source %s removed from workspace %q\n", pos[0], *ws)
	return 0
}

func cmdSecretSourceShow(args []string) int {
	fs := flag.NewFlagSet("secret source show", flag.ContinueOnError)
	ws := workspaceFlag(fs)
	fs.Usage = func() { secretSourceUsage(os.Stderr) }
	if code, done := parseFlags(fs, args); done {
		return code
	}
	vault, wsDir, err := openWorkspaceVault(*ws)
	if err != nil {
		// Without the passphrase the settings can still be shown, not which credentials are stored.
		wsDir, vault = filepath.Join(wsRoot, *ws), nil
		fmt.Fprintln(os.Stderr, "secret source show: the vault is locked, so the credentials are not checked:", err)
	}
	sources, err := workspace.SecretSources(wsDir, vault)
	if err != nil {
		fmt.Fprintln(os.Stderr, "secret source show:", err)
		return 1
	}
	if len(sources) == 0 {
		fmt.Println("no secret sources (nocturn secret source add TYPE --name … ; see nocturn secret source help)")
		return 0
	}
	for _, s := range sources {
		fmt.Printf("%s  %s", s.Name, s.Type)
		order := slices.Sorted(maps.Keys(s.Settings))
		if p, ok := provider.Lookup(s.Type); ok {
			order = p.Settings.Ordered()
		}
		for _, key := range order {
			if v := s.Settings[key]; v != "" {
				fmt.Printf("  %s %q", key, v)
			}
		}
		fmt.Printf("  sync every %s  %d items with an alias\n", s.SyncEvery, s.Aliases)
		if vault != nil {
			if s.Complete() {
				fmt.Println("  credentials: stored")
			} else {
				fmt.Printf("  credentials: incomplete (stored: %s) — add it again with --name %s --replace\n", strings.Join(s.Stored, ", "), s.Name)
			}
		}
	}
	return 0
}
