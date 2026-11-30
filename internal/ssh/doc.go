// Package ssh is the ssh consumer of a secret (ADR-28, ADR-35): ssh_exec, a built-in tool that runs
// one command on a server with an SSH key the model names by its alias and never sees, and the
// workspace's trusted host keys (KnownHosts).
//
// A call goes through four doors, each its own and in this order:
//
//  1. The command is parsed into words (sshgate.Parse); what a shell would interpret is refused, and
//     what leaves is every word single-quoted (Argv.Wire), so the login shell on the server runs
//     exactly those words. The words are scanned for a stored secret before they leave.
//  2. The permission tree decides "<user>@<host> <command>" (sshgate.Kind): the user is the secret's
//     login there (Keys.Login), never the model's choice.
//  3. The host's key: a host with a trusted key must present exactly that key, and a changed one is
//     refused until the owner removes the old one; a host nobody trusted yet is asked about once, its
//     key read by a connection that ends before anything is authenticated (sshgate.HostKeyKind), and
//     kept in the workspace's ssh-hosts.json when approved. A host key is never trusted blindly.
//  4. The secret: the tree decides "<alias>@<host>" (secret.UseKind) and the key is resolved
//     host-side (Keys.Key); the leak scanner learns it, its lines and its passphrase.
//
// The model gets the exit code, stdout and stderr, each cut at Limits.MaxOutput with a marker saying
// how much was not shown, and a command that runs past its timeout is killed.
package ssh
