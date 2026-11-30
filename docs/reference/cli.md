# Command line

`nocturn help` prints the short list, `nocturn <command> -h` one command's usage. Variables:
[Configuration](configuration.md).

- Run every command from the folder that holds `.env` and `nocturn-data/`.
- Flags take one dash or two, before or after the arguments (`voices`, `knowledge`: before). Exit
  codes: `0` success, `1` failed, `2` wrong use; `-h` exits `0`.
- **Needs**: *endpoint* = `OPENAI_BASE_URL` or `OPENAI_API_KEY`; *vault* = `NOCTURN_MASTER_PASSPHRASE`;
  *daemon* = a daemon on this machine, reached at `--addr` with `nocturn-data/cli-bearer`. A command
  without **Needs** works on the folders alone.

| Common flag | Default | Meaning |
|---|---|---|
| `-w`, `--workspace` | `main` | the workspace |
| `--addr` | `:8080` | the daemon to ask |
| `--reload` | `false` | `perms set`, `perms clear`, `remote allow`: tell the daemon now |

## Terminal chat

`nocturn` — full-screen chat in `main`; runs every workspace's scheduled agents while open and asks
approvals here. Needs: endpoint, a real terminal (piped, it exits `2`). Log: `nocturn-data/nocturn.log`.

| Key or command | Action |
|---|---|
| `Enter` / `Tab`, `Shift+Tab` | send, or open what the list points at / next, previous region |
| `Ctrl+P` | palette: new chat, open chat, fire agent, workspace, logs, delete chat, quit |
| `Ctrl+N` / `Ctrl+K` / `Ctrl+L` | new chat / what the workspace can do and what is broken / log pane |
| `Ctrl+C` / `Ctrl+Q` | cancel the running turn (never quits) / quit |
| `1`-`9`, `↑` `↓` `Enter`, `n` `Esc` | in an approval: choose an answer (`1` is once), pick one, deny |
| `/new`, `/chats`, `/help`, `/open <id>` | new chat, conversation list, palette, open a chat or agent run |
| `/agents`, `/fire <name> [task]` | the palette on fireable agents; run an agent now |
| `/quit`, `/exit` | quit; any other `/text` goes to the model |

## serve

`nocturn serve [--host <address>] [--port <port>] [--no-web]` — the daemon: workspaces, agents,
`/ws`, `/mcp`, `/healthz`, `/metrics` (when enabled), browser UI. Logs a pairing code while no device
that can pair others is paired. Needs: endpoint.

| Flag | Default | Meaning |
|---|---|---|
| `--host` | `$NOCTURN_HOST`, else all interfaces | interface; `127.0.0.1` for this machine only |
| `--port` | `$NOCTURN_PORT`, else `8080` | port |
| `--no-web` | `false` | no browser UI; the protocol is unaffected |

## pair

`nocturn pair [--open] [--addr <address>]` — a new pairing code and link: six digits, five minutes,
five attempts, one device; replaces any earlier code. Needs: daemon.

Flag: `--open` (default `false`) opens the link in the default browser.

## reload

`nocturn reload [-w <workspace>] [--addr <address>]` — re-reads agents, skills, plugins, MCP servers
and `permissions.json` (no file watcher exists), prints what it holds; waits up to 3 minutes for MCP
servers. Needs: daemon.

## health

`nocturn health [--addr <address>]` — exits `0` when the daemon answers `GET /healthz`, else `1`.

## mcp-client

`nocturn mcp-client add <name> [--addr <address>]` — enrols an MCP client as a device of class
`agent`, prints its bearer token once for `/mcp` (`/mcp/<workspace>` for another workspace). No tools
until [`remote allow`](#remote). Needs: daemon.

## agent

`nocturn agent show|accept <name> [-w <workspace>]` — `show`: what `tools:` asks for beside the
agent's column. `accept`: each of those tools gets the cell its kind gives an unwatched run,
replacing what was there. A daemon sees it at its next reload.

## perms

```text
nocturn perms show [--holder <holder>] [--node <node>] [--all] [-w <workspace>]
nocturn perms set <holder> <node> [target] allow|ask|off [--lock] [--reload] [-w <workspace>]
nocturn perms clear <holder> <node> [target] [--reload] [-w <workspace>]
```

Edits `permissions.json`. Holders: `chat`, `voice`, `agent:<name>`, `remote:<device id or name>`,
`ext:<name>`. Nodes: a built-in tool, `mcp/<server>/<tool>`, `plugin/<name>/<tool>`, or a group
(`mcp/<server>`). Target: host, path, address or SSH pattern; allow `"*"` for every target.

| Flag | Default | Meaning |
|---|---|---|
| `--holder` | `chat` | `show`: whose column |
| `--node` | | `show`: one node or group across all holders |
| `--all` | `false` | `show`: include places off by default |
| `--lock` | `false` | `set`: answers can no longer allow here or below |

```sh
nocturn perms set agent:digest http_read "*.home.example" allow --reload
```

## remote

`nocturn remote allow <device> <tool>... [--reload] [-w <workspace>]`,
`nocturn remote show <device> [-w <workspace>]` — `allow`: tools (built-in by name, others by node) for a paired device (id or name), each with the
cell its kind gives an unwatched caller (non-built-in: ask). `show`: name, class, column.

## voice

`nocturn voice [--port <port>] [-w <workspace>]` — test harness at `http://127.0.0.1:<port>/voice`,
no pairing, no authentication; approvals per `NOCTURN_VOICE_APPROVE`. Needs: `GEMINI_API_KEY`,
`GEMINI_LIVE_MODEL`.

Flag: `--port` (default `8788`) the loopback port.

## enroll

`nocturn enroll --device <name|id> [--seconds <n>] [--addr <address>]` — a voice satellite records its
microphone, written as WAV to `NOCTURN_VOICE_CAPTURE` when set. It fails, and records nothing, when no
device or several have that name, or the device is not connected. Needs: daemon.

| Flag | Default | Meaning |
|---|---|---|
| `--device` | | required: the satellite's name (any case), or its id when names repeat |
| `--seconds` | `60` | 1 to 120 |

## voices

`nocturn voices ls|add|rm [--device <device>] [-w <workspace>] [<person> [<file or folder>...]]` —
edits `voices.json` (a daemon reads it at start): `ls` who is known, `add <person> <files>` enrols
from 16 kHz mono 16-bit WAV (a folder: its `*.wav`; needs `NOCTURN_SPEAKER_MODEL`), `rm <person>`.

Flag: `--device` (`add`, required) what recorded, such as `satellite` or `phone`.

## knowledge

`nocturn knowledge index|status|ls [-w <workspace>]` — on `<workspace>/mnt/knowledge/`: `index`
syncs the index, sending changed documents to the embedding endpoint (a daemon does it every
minute), and names each file it could not index, with why, and indexes the rest; `status` folder, index file, counts; `ls` indexed documents. Needs:
`NOCTURN_EMBED_BASE_URL` or `OPENAI_BASE_URL`.

## auth

`nocturn auth <provider> [-w <workspace>] [--scope "<scopes>"] [--client-id <id> [--client-secret-stdin]]`
— OAuth for a plugin or MCP server (by folder name): prints a consent URL, catches the redirect on
this machine, stores the token, asks the daemon at `NOCTURN_PORT` to reload. For a server whose
authorization server registers no clients it prints the `oauth` block to put into the server's
`extensions/<server>/mcp.json`. Needs: vault.

| Flag | Default | Meaning |
|---|---|---|
| `--scope` | | space- or comma-separated scopes; MCP server with `"auth": "oauth"` only |
| `--client-id` | | your own OAuth client, for a provider that ships none |
| `--client-secret-stdin` | `false` | read that client's secret from stdin |

## secret

```text
nocturn secret set <target> [-w <workspace>]                                   (value on stdin)
nocturn secret set <extension>/<credential> --ref <source>:<item> [-w <workspace>]
nocturn secret set vault/<name> --host <host>... [--header <h>] [--prefix <p>]  (value on stdin)
nocturn secret set vault/<name> --ssh-user <user> --host <host>...             (private key on stdin)
nocturn secret rm <target> | ls   [-w <workspace>]
nocturn secret source add <type> | set <name> | remove <name> | show | help   [-w <workspace>]
```

Targets: `<extension>/<credential>`, `<extension>`, `mail/imap`, `mail/smtp`, `vault/<name>` (node
`secret/vault/<name>`). `ls`: names only. `source`: mirrors a store's items as `secret/<alias>`, no
values copied; type `bitwarden` (a Vaultwarden or Bitwarden collection), whose `add` reads from stdin,
one per line: API key client ID, client secret, account email, master password. `set` keeps the
credentials (new `--url`: `add --replace`); `remove` (`rm`) drops item rules too; `show` (`ls`)
lists sources; `help` lists types and needs nothing. Needs: vault.

| Flag | Default | Meaning |
|---|---|---|
| `--ref` | | point the credential at a source item instead of storing a value |
| `--host` | | `vault/`, repeatable: an exact host the value may be sent to |
| `--header`, `--prefix` | `Authorization`, `Bearer ` | `vault/`: the header the value rides in, text before it (no default prefix with another header) |
| `--ssh-user` | | `vault/`: the value is an SSH private key for this user at each `--host` |
| `--name` | from settings, e.g. `vault-home` | `source`: lowercase, digits, `-`, at most 32; not `vault`, `ext`; taken is refused |
| `--replace` | `false` | `source add`: replace that source's settings and credentials; aliases, rules stay |
| `--sync` | `5m` | `source`: interval, at least `30s` |
| `--url` | | `bitwarden`, required: `https://` (`http://` to this machine only) |
| `--collection` | | `bitwarden`, required: id or name |
| `--organization` | | `bitwarden`: id or name, when the collection name is not unique; `""` clears on `set` |

## config

`nocturn config <extension> [<setting>=<value>...] [-w <workspace>]` — no assignments: the declared
settings and values; with them: merge, check the whole set, write `extensions/<extension>/config.json`.

## ssh

`nocturn ssh hosts|forget [<host>] [-w <workspace>]` — `hosts` (`ls`): host keys `ssh_exec` trusts,
fingerprint, who approved when. `forget <host>` (`rm`): untrust; the next command there asks again.

## mail

`nocturn mail setup --user <address> [--imap <host:port>] [--smtp <host:port>] [--from <address>] [-w <workspace>]`
(password on stdin), `nocturn mail check [-w <workspace>]` — `setup` logs in to both servers, then writes
`mail/mail.json` and the password (again: replaces); `check` reports. To remove, delete `mail/`.
Needs: vault. After `setup`, `nocturn reload` gives a running daemon the mail tools.
[How to add your mailbox](../how-to/add-your-mailbox.md).

| Flag | Default | Meaning |
|---|---|---|
| `--user` | | required: the login, usually the address |
| `--from` | `--user` | the sender address |
| `--imap`, `--smtp` | discovered | IMAP, submission server |

## ls

`nocturn ls [-w <workspace>]` — without `-w` (no default here) the workspaces, as the daemon opens
them (a dot-folder such as `.trash` is none); with it, the workspace's plugins (each with the tools
it gives the model), MCP servers, agents and skills, anything skipped on stderr with the reason.

## version

`nocturn version` (`--version`, `-v`) — prints `nocturn <version>` (`dev` from source).
`nocturn help` (`-h`, `--help`): the short list.
