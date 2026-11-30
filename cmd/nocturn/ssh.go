package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"text/tabwriter"
	"time"

	"github.com/efuturetoday/nocturn/internal/workspace"
)

// cmdSSH shows and removes the SSH host keys a workspace trusts: `nocturn ssh hosts|forget`. It works
// on the folder, as the daemon reads the file on every connection.
func cmdSSH(args []string) int {
	if len(args) == 0 {
		sshUsage(os.Stderr)
		return 2
	}
	switch args[0] {
	case "hosts", "ls":
		return cmdSSHHosts(args[1:])
	case "forget", "rm":
		return cmdSSHForget(args[1:])
	case "help", "-h", "--help":
		sshUsage(os.Stdout)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "nocturn ssh: unknown subcommand %q\n\n", args[0])
		sshUsage(os.Stderr)
		return 2
	}
}

func sshUsage(w io.Writer) {
	_, _ = io.WriteString(w, `usage: nocturn ssh hosts [-w workspace]
       nocturn ssh forget <host> [-w workspace]

hosts lists the host keys ssh_exec trusts: each was approved by a person the first time a command
went to its host. forget removes one; the next command to that host asks about its key again, which
is how a key that changed (a reinstalled server, or someone in between) is approved.
`)
}

func cmdSSHHosts(args []string) int {
	fs := flag.NewFlagSet("ssh hosts", flag.ContinueOnError)
	ws := workspaceFlag(fs)
	fs.Usage = func() { sshUsage(os.Stderr) }
	pos, code, done := parseArgs(fs, args)
	if done {
		return code
	}
	if len(pos) != 0 {
		fs.Usage()
		return 2
	}
	hosts, err := workspace.KnownHostsIn(filepath.Join(wsRoot, *ws)).List()
	if err != nil {
		fmt.Fprintln(os.Stderr, "ssh hosts:", err)
		return 1
	}
	if len(hosts) == 0 {
		fmt.Printf("workspace %q trusts no SSH host key yet\n", *ws)
		return 0
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "HOST\tTYPE\tFINGERPRINT\tADDED\tBY")
	for _, h := range hosts {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", h.Host, h.Type, h.Fingerprint, h.Added.Local().Format(time.DateTime), h.By)
	}
	_ = tw.Flush()
	return 0
}

func cmdSSHForget(args []string) int {
	fs := flag.NewFlagSet("ssh forget", flag.ContinueOnError)
	ws := workspaceFlag(fs)
	fs.Usage = func() { sshUsage(os.Stderr) }
	pos, code, done := parseArgs(fs, args)
	if done {
		return code
	}
	if len(pos) != 1 {
		fs.Usage()
		return 2
	}
	had, err := workspace.KnownHostsIn(filepath.Join(wsRoot, *ws)).Forget(pos[0])
	switch {
	case err != nil:
		fmt.Fprintln(os.Stderr, "ssh forget:", err)
		return 1
	case !had:
		fmt.Printf("workspace %q trusts no key for %s\n", *ws, pos[0])
	default:
		fmt.Printf("forgot the host key of %s; the next command to it asks about its key\n", pos[0])
	}
	return 0
}
