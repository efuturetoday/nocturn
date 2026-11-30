# How nocturn works

This page explains how nocturn is built and what its security model defends against: the pieces,
the path one request takes, and the limits.

## The pieces

nocturn is one Go binary with no database and no cloud service of its own. `nocturn serve` is the
daemon the phone app and the browser connect to; `nocturn` alone is a terminal chat. Everything it
knows lives in `nocturn-data/`, one folder per workspace.

The source has two halves, and the line between them matters most:

- **`agentkit/`, the engine.** It drives a model through tool calls and knows nothing about
  permissions. It has no dependencies outside the standard library.
- **`internal/`, the boundary.** Everything that decides, isolates or keeps: the permission tree,
  the sandbox, the vault, approvals, transcripts, the workspace that puts them together, and the
  surfaces (`internal/serve` for the app, `internal/tui` for the terminal).

The engine cannot skip a check because it does not contain one: every tool it is handed already
checks itself against the tree. The app (`mobile/`) is Angular under Capacitor; the daemon serves the
same bundle to a browser. On the home network the app finds the daemon by mDNS and pairs with a
six-digit code.

## One request, end to end

```mermaid
flowchart TD
    A([You type, or an agent fires]) --> C[agentkit asks the model]
    C --> D{Answer or tool call?}
    D -->|answer| Z([Streamed to every device])
    D -->|tool call| F{Permission tree, in the holder's column}
    F -->|allow| J[Egress scan, then the credential is added for that host]
    F -->|off| X([Refused; the model is told])
    F -->|ask| H{You, on your phone}
    H -->|hold to allow| J
    H -->|deny or no answer| X
    J --> K[The request leaves]
    K --> L[Ingress scan: secrets redacted]
    L --> C
```

A tool call is a proposal until the tree, and where it asks a person, has decided. Every way out
(the model's own call, a script's `nocturn.call`, a plugin's request, an MCP server's tool) arrives
at a tool that checks itself against the same tree.

## Security model

The design assumes two hostile parties and defends against each differently.

- **Text the model reads.** A web page, a mail or a tool's answer can carry instructions, and a
  model cannot reliably ignore them (prompt injection). So nocturn does not rely on the model: what
  each holder may do is decided outside it, by the permission tree, and anything that reaches out or
  changes something asks you on a second device by default. The question is written from the action
  (tool, kind, target), not from the model's words, so injected text cannot dress it up.
- **Code you install.** A plugin's JavaScript, or a script the model writes for `code_run`, runs in a
  WebAssembly sandbox (QuickJS on wazero) with no files, no network and no environment. Its one way
  out is `nocturn.call(tool, args)` into the same gated tools, limited to what its manifest declared,
  and it must pass both its own column and that of whoever it works for. Memory is capped and a
  deadline stops a runaway guest.

**Nothing to steal.** Secrets are encrypted per workspace and never placed in the model's context.
The model names a secret; the host adds its value to a request only for the host it is bound to,
after scanning the request for stored secrets, and redacts any that come back. A secret's value is
accepted only over a private connection and never sent back to a device.

**Devices have classes.** A phone or browser may answer approvals and pair new devices; a voice
satellite may only speak in its room and can never approve; an MCP client may only call what its
column holds, and its asks come to you. Device credentials are stored as hashes and can be revoked.

**Library entries are signed.** Every entry of a remote catalog carries an Ed25519 signature by a key
compiled into the daemon, and installing shows what the entry declares before you accept.

## What it does not defend against

- **A compromised host.** Anything running as your user can read the process; the vault's passphrase
  comes from the environment. Disk encryption and OS isolation are the layer below.
- **Your model provider.** Its output is gated, but the endpoint sees your conversations. Choose it
  as you would a hosting provider.
- **Plain HTTP on your network.** The daemon has no TLS of its own; on the home network chats,
  approvals and device credentials travel unencrypted. Use a VPN or a TLS proxy from outside
  ([how](how-to/reach-nocturn-from-outside.md)).
- **Audio and physical access.** The leak scanner reads text, not speech; a phone in someone else's
  hand can approve.
- **Unsigned folders.** An extension you copy into a workspace by hand is not signed or reviewed.

There is no append-only audit log yet, and voice is experimental. To report a vulnerability, see
[SECURITY.md](../SECURITY.md).
