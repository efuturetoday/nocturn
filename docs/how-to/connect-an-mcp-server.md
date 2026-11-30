# How to connect an MCP server

This guide gives the assistant the tools of a remote MCP server, either from the Library or by its
address. It assumes nocturn is running with `NOCTURN_MASTER_PASSPHRASE` set and a paired phone that
may manage the workspace. nocturn connects over HTTPS only; it does not start local (stdio) servers.

## From the Library

1. In the app, open **Extensions** and switch to the **Library** tab.
2. Find the server on a shelf, or set **What it is** to **MCP servers** and type into **Search the
   Library**.
3. Open its card and read the page: **What it may reach** names the host it dials and where its
   token may go; **What you need** names a token or a sign-in.
4. Tap **Install into main**.
5. Finish what the page lists under **Left to do**: **Sign in** for an account, or a token
   ([How to give a server its token](give-a-server-its-token.md)).

## By its address

1. In the app, open **Extensions** and tap **Add an MCP server by address**.
2. Fill in **Name** (lowercase, at most 32 characters, for example `acme`; it prefixes every tool,
   `acme_search`), **Address** (`https://acme.example/mcp`) and **Sign-in**: **None**, **Token** or
   **Sign-in**, as the server's documentation says.
3. For **Token**, tap **Set token** and paste it, or pick one you keep.
4. Tap **Add server**.
5. For **Sign-in**, tap **Sign in** on the server's row. The provider's page opens in the phone's
   browser and returns to the app; the token stays with nocturn and never reaches the phone. A
   sign-in completes only in the installed app, not in a browser tab.

From the files instead, on the machine nocturn runs on:

```bash
mkdir -p nocturn-data/workspaces/main/extensions/acme
echo '{ "url": "https://acme.example/mcp", "auth": "oauth" }' \
  > nocturn-data/workspaces/main/extensions/acme/mcp.json
nocturn auth acme      # prints a consent URL; open it in a browser on this machine
nocturn reload
```

For a server that takes a token, write `"auth": "token"` and store it with
`printf %s "$TOKEN" | nocturn secret set acme` in place of `nocturn auth`. Leave `auth` out for a
server that needs nothing.

## Result

The server appears on the **Installed** tab, `connecting` at first, then `connected` with its tools;
`nocturn reload` prints it with its state and tool count. Ask for something it does: the first call
asks you before it goes to the server's host. Agents, voice and paired devices get none of its tools
until you allow them ([The permission tree](../tour.md#the-permission-tree)).

If it shows `needs sign-in`, sign in; if `failed`, tap **Details** for the server's error and check
the address. To remove it, tap **Remove** on its page; its token goes with it.

See also: [Extensions and the Library](../tour.md#extensions-and-the-library) ·
[`nocturn auth`](../reference/cli.md#auth) · [How to give a server its token](give-a-server-its-token.md)
