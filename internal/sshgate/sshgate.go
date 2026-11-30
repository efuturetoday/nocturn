// Package sshgate is what a command on a remote host means to the gate (ADR-35): the Kind ssh_exec
// checks, its target "<user>@<host> <command>", how a rule's pattern covers one (Match) and which
// wider rule an answer may choose (Suggest). Like netgate and pathgate it is a leaf: the permission
// tree's ssh target type matches through it, and the tool that runs commands (internal/ssh) builds
// its targets with it.
//
// A command is never handed to a shell as the model wrote it. Parse reads it into words with a
// shell's quoting and refuses everything else a shell would interpret; Wire quotes every word for
// the remote login shell. So a rule that allows "docker ps *" allows docker with ps and arguments,
// and nothing chained, piped or substituted behind it: "docker ps; rm -rf /" is refused before it is
// checked, and "docker ps ';' rm" runs docker with the arguments ";" and "rm". A pipeline is
// `sh -c '…'`, a command of its own that only a rule naming sh covers.
package sshgate

import "github.com/efuturetoday/nocturn/internal/kinds"

// Kind is the gate Kind of running a command over SSH. Its Target is "<user>@<host> <command>"
// (Target), the host with its port when that is not 22.
const Kind = "ssh"

// Spec registers Kind: a command on a server asks wherever somebody could answer, and never by voice
// (a speaker in a room must not run anything on a server). Its target type is the tree's "ssh", and
// trusting a new host's key is its confirmation.
var Spec = kinds.Spec{Kind: Kind, Attended: kinds.Ask, Unattended: kinds.Ask, Target: "ssh", Confirms: []string{HostKeyKind}}

// HostKeyKind is the gate Kind of trusting a host's key on the first connection to it. Its Target is
// "<host> <key type> <fingerprint>" (HostKeyTarget). It is no node of the tree and nothing remembers
// an answer to it there: an approved key is kept in the workspace's known hosts.
const HostKeyKind = "ssh.hostkey"

// HostKeySpec registers HostKeyKind: a confirmation of Kind (Spec.Confirms), asked of a person every
// time a host is new, never by voice.
var HostKeySpec = kinds.Spec{Kind: HostKeyKind, Attended: kinds.Ask, Unattended: kinds.Ask}

// HostKeyTarget is the Target of a host key's check: "fw.example ssh-ed25519 SHA256:…".
func HostKeyTarget(address, keyType, fingerprint string) string {
	return address + " " + keyType + " " + fingerprint
}
