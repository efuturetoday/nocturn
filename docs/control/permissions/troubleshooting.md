---
type: troubleshooting
---

# Troubleshooting permissions

## I allowed the tool, and it still asks

A tool with targets is allowed per target: allow on `http_read` itself covers no host. The command
line says so:

```text
note: allow on builtin/http_read covers no target (it takes host patterns): allow on "*" for every one
```

In the app, Allow is not offered on the tool's own row for the same reason. Allow a pattern such as
`*.home.example`, or **Any host** (`*`) if you mean every one.

## A host under an allowed pattern still asks

When several patterns match, the strictest wins. If `*.home.example` allows and `nas.home.example`
asks, the NAS asks. Open the tool in **Permissions** and look for the stricter pattern.

## An agent cannot use a tool

An agent starts with every tool off, and asking for a tool in `tools:` gives it nothing. Grant its
request in **Permissions** or with `nocturn agent accept <name>`
([Allow a tool for an agent](allow-a-tool-for-an-agent.md)).

## My edit with nocturn perms has no effect

The daemon reads `permissions.json` at start and at a reload. Add `--reload` to the command, or run
`nocturn reload` afterwards.

## nocturn perms says the workspace has no permissions.json yet

```text
perms set: nocturn-data/workspaces/main has no permissions.json yet; open the workspace once (nocturn, or nocturn serve) so what it had before is carried over, then edit
```

Start the daemon once, so it creates the file, then edit. Run the command from the folder that holds
`nocturn-data/`.

## A lock cannot be set on allow

```text
perms set: permtree: builtin/http_write [*] for chat: a lock holds Off or Ask, without expiry
```

A lock keeps a place at ask or off. Set the cell to `ask` with `--lock`.

## A row says "blank cheque"

The holder may use the tool on any target without asking, through `*` or an allow without a
pattern. That may be what you want; the warning makes sure it is a choice.

## A secret says "no destination · cannot be used"

The secret names no host it may be sent to, so nothing can use it. For a Vaultwarden item, give the
item an `https://` URI with the host
([Connect Vaultwarden](../secrets/connect-vaultwarden.md)).

## The model does not mention a tool at all

The tool is off for that holder, so the model is not shown it. Set the cell to ask or allow. A tool
that needs its part configured (a mailbox, an embedder, an image model) does not exist until it is.
