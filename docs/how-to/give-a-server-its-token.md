# How to give a server its token

This guide gives an MCP server or a plugin the token it needs, either pasted into nocturn's vault or
taken from a Vaultwarden collection, without the assistant ever seeing it. It assumes nocturn runs
with `NOCTURN_MASTER_PASSPHRASE` set and the server or plugin is installed
([How to connect an MCP server](connect-an-mcp-server.md)).

A value is accepted only over a private connection: the machine nocturn runs on, TLS, or a device on
the home network. Elsewhere the app shows the command to run on the machine instead.

## Paste it into nocturn's vault

1. In the app, open **Extensions** and tap the server or plugin.
2. Tap **Set token** (a plugin names its credential, for example **Set key**).
3. Paste the value and tap **Save token**.

The line now reads **set**, **nocturn's vault**. The value is never shown again, and it is sent only
to that server's host.

From the terminal, on the machine nocturn runs on, in the folder it runs from:

```sh
printf %s "$TOKEN" | nocturn secret set acme          # an MCP server
printf %s "$TOKEN" | nocturn secret set weather/apikey   # a plugin's credential
nocturn reload
```

The value is read from stdin, so it stays out of your shell history. `nocturn secret ls` lists what
is stored, names only.

## Take it from Vaultwarden

1. In Vaultwarden, give nocturn a user of its own with read access to one collection, say `nocturn`,
   and put the item into it. Give the item an `https://` URI with the server's host: nocturn sends it
   to that host and no other. Logged in as that user, note its API key under **Settings → Security
   → Keys → View API key**.
2. In the app, open **Extensions**, tap **Vaultwarden** under **Built in**, then **Add Vaultwarden**.
   Fill in **Server** (`https://vault.home.example`), **Collection**, and under **Account** the API
   key's client ID and secret, the account's email and its master password. Tap **Add Vaultwarden**.
3. When the source shows **Connected**, open the server or plugin, tap **Set token** and pick the
   item under **Or use one you keep**. nocturn keeps a reference, not a copy.

From the terminal, the four account values go in on stdin, one per line:

```sh
printf '%s\n' "$CLIENT_ID" "$CLIENT_SECRET" nocturn@home.example "$MASTER_PASSWORD" | \
  nocturn secret source add bitwarden --name vault-home \
    --url https://vault.home.example --collection nocturn
nocturn secret source show
```

## An SSH key

For [`ssh_exec`](../reference/tools.md#ssh_exec): in the app, open **Extensions**, tap **SSH**, then
**Add an SSH key**; fill in **Hosts**, **User** and **Name**, paste the unencrypted private key and
tap **Add SSH key**. Or from the terminal:

```sh
nocturn secret set vault/fw-admin --ssh-user admin --host fw.home.example < ~/.ssh/nocturn_fw
```

The first command on a host asks you to trust its host key; compare the fingerprint with the
server's own.

## Result

An MCP server reconnects and shows `connected` with its tools; a plugin's calls now carry the
credential. Neither the assistant nor the plugin's code ever sees the value: nocturn adds it to the
request on the way out ([Secrets and the vault](../tour.md#secrets-and-the-vault)).

See also: [`nocturn secret`](../reference/cli.md#secret) · [How to add your mailbox](add-your-mailbox.md)
