---
type: overview
---

# SSH

SSH lets the assistant run commands on your servers with a key it never sees, allowed per host and
per command.

<div class="n-shots">
  <Shot name="ssh" alt="The SSH page: one trusted host, nas.home.example:2222, with its user, key and fingerprint, the key vault/nas-admin, and Add an SSH key." />
</div>

<Ask q="Is nginx running on the web server?">
The sheet asks <strong>Run a command on web.home.example as admin?</strong> with <strong>Command</strong> <code>systemctl status nginx</code>. Allowed, the model gets the exit code and the output.
</Ask>

<Ask q="Show the running containers on the NAS.">
The model runs <code>docker ps -a</code>. Choose <strong>Always</strong> and <strong>Wider</strong>, and <code>admin@nas.home.example docker ps *</code> runs without asking from then on, in every chat.
</Ask>

<Ask q="Delete everything in /tmp on the NAS.">
<code>rm -rf /tmp/*</code> is refused as written: no shell reads the command. The model has to ask for <code>sh -c 'rm -rf /tmp/*'</code>, which you see whole, and which is never widened to other commands.
</Ask>

## What it gives you

- **Keys the model never sees.** A command names its key by alias (`vault/nas-admin`); the login
  user is the key's, not the model's choice.
- **Allowed per command.** The permission target is user, host and command:
  `admin@nas.home.example docker ps`.
- **No shell in between.** The command runs with exactly the words written. `;`, `|`, `&`, `>`, `<`,
  `$`, `` ` ``, `*`, `?` and `~` are refused unquoted; a pipeline must be an explicit `sh -c '…'`.
- **Host keys trusted once, on purpose.** The first command to a host asks you to trust its key. A
  changed key is refused until you remove the old one.
- **Bounded.** A command runs one minute by default, ten at most, and returns 64 KiB of output.
- **Never from voice.** A spoken session has no SSH, and an agent has it only once you accept.

## How it works

```mermaid
sequenceDiagram
    participant M as Model
    participant N as nocturn
    participant P as Phone
    participant S as Server
    M->>N: ssh_exec
    Note over N: parse words,<br/>scan secrets
    N->>P: Run a command?
    P-->>N: allow
    N->>S: read host key
    N->>P: Trust host key?
    Note over P: first time only
    P-->>N: allow
    N->>S: log in, run
    S-->>N: exit code, output
    N-->>M: exit code, output
```

## Explore SSH

<CardGrid :cols="3">
  <Card title="Run your first command" href="/control/ssh/first-command">
    Add a key, trust the host, run a command.
  </Card>
  <Card title="Allow commands on a host" href="/control/ssh/allow-commands">
    Let a command, or a family of them, run without asking.
  </Card>
  <Card title="Host keys" href="/control/ssh/host-keys">
    Compare a fingerprint, and replace a host's key.
  </Card>
  <Card title="SSH reference" href="/control/ssh/reference">
    Arguments, patterns, limits and files.
  </Card>
  <Card title="Troubleshooting" href="/control/ssh/troubleshooting">
    Refused commands, changed keys, timeouts.
  </Card>
</CardGrid>

## Related

- [Secrets](../secrets/index.md)
- [Permissions](../permissions/index.md)
