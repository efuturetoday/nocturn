package sshgate

import (
	"path"
	"slices"
	"strings"
)

// runners are the programs whose arguments are a command, a script or code of their own: shells,
// interpreters, and the programs that run another one (as another user, later, in a container, for
// every line of their input). A widening that fixes one of them and leaves the rest to "*" would
// allow whatever that command, script or code is, so Suggest offers none for them. A program is
// named by its file name with a trailing version taken off, so /usr/bin/python3.12 is python.
var runners = []string{
	// shells
	"sh", "ash", "bash", "dash", "zsh", "ksh", "mksh", "fish", "csh", "tcsh", "busybox",
	// interpreters
	"python", "pypy", "perl", "ruby", "irb", "php", "node", "nodejs", "deno", "bun", "lua", "luajit",
	"tclsh", "wish", "expect", "rscript", "julia", "pwsh", "powershell", "osascript", "awk", "gawk",
	"mawk", "nawk", "make", "gmake",
	// programs that run another program named in their arguments
	"env", "sudo", "doas", "su", "runuser", "pkexec", "xargs", "parallel", "find", "nice", "nohup",
	"time", "timeout", "exec", "command", "builtin", "eval", "stdbuf", "ionice", "chrt", "taskset",
	"setsid", "setpriv", "chroot", "nsenter", "unshare", "flock", "script", "watch", "strace",
	"ltrace", "gdb", "systemd-run", "sg", "newgrp", "ssh", "at", "batch",
}

// runnerCommands are the subcommands that run a command of their own in their arguments: a shell
// in a container, an alias git defines with -c.
var runnerCommands = [][]string{
	{"docker", "exec"}, {"docker", "run"}, {"docker", "compose", "exec"}, {"docker", "compose", "run"},
	{"docker-compose", "exec"}, {"docker-compose", "run"},
	{"podman", "exec"}, {"podman", "run"}, {"nerdctl", "exec"}, {"nerdctl", "run"},
	{"kubectl", "exec"}, {"kubectl", "run"}, {"kubectl", "debug"},
	{"lxc", "exec"}, {"incus", "exec"}, {"git", "-c"},
}

// program is how a word names a program for runners: its file name, lower case, with a trailing
// version (python3.12, php8, lua5.4) taken off.
func program(word string) string {
	name := strings.ToLower(path.Base(word))
	if trimmed := strings.TrimRight(name, "0123456789."); trimmed != "" {
		return trimmed
	}
	return name
}

// runsACommand reports whether the fixed first words of a command name a runner: one of them is a
// runner, or they and a runner's subcommand are the start of one another ("docker" and
// "docker exec" both are; "docker ps" is not).
func runsACommand(fixed Argv) bool {
	names := make([]string, len(fixed))
	for i, w := range fixed {
		names[i] = program(w)
		if slices.Contains(runners, names[i]) {
			return true
		}
	}
	for _, rc := range runnerCommands {
		n := min(len(rc), len(names))
		if slices.Equal(rc[:n], names[:n]) {
			return true
		}
	}
	return false
}
