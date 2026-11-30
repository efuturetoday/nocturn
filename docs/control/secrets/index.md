---
type: overview
---

# Secrets

Secrets are the tokens, passwords and keys nocturn uses for you, kept so the model can name them but
never see them.

<div class="n-shots">
  <Shot name="token-sheet" alt="The sheet Token for portainer: a field to paste the token, kept in nocturn's vault and sent only to portainer.home.example, or one you keep: Portainer API from Vaultwarden." />
  <Shot name="vaultwarden" alt="The Vaultwarden source vault-home: Connected, its server, collection, organisation, sync every 5 minutes, 6 items." />
</div>

<Ask q="Restart the Immich stack in Portainer.">
The Portainer server's tool runs with its token added on the way to <code>portainer.home.example</code>. The model only ever saw the tool.
</Ask>

<Ask q="Check the router's status page with the router-admin login.">
The call names the secret <code>router-admin</code>. In a chat it asks first, then the value is added for the router's host and no other.
</Ask>

<Ask q="Print the Portainer token.">
The model has no way to: no tool returns a value, and a value in any answer is replaced with <code>[REDACTED]</code> before the model reads it.
</Ask>

## What it gives you

- **Values the model never sees.** The model names a secret; nocturn adds its value to the request
  on the way out.
- **Bound to hosts.** Every secret names the exact hosts it may go to. Anywhere else is off.
- **Encrypted per workspace.** One vault per workspace, unlocked by `NOCTURN_MASTER_PASSPHRASE`.
- **Your Vaultwarden, mirrored.** Point nocturn at one collection; it keeps references, not copies,
  and syncs every five minutes.
- **Scanned both ways.** A request that carries a stored value or a known token shape is blocked;
  a value coming back is redacted.
- **Typed privately.** A value travels to the daemon only from its own machine, the home network,
  or over TLS.

## How it works

```mermaid
sequenceDiagram
    participant M as Model
    participant N as nocturn
    participant V as Vault
    participant H as Portainer
    M->>N: portainer tool
    Note over N: tree check,<br/>scan request
    V-->>N: token
    N->>H: request + token
    H-->>N: answer
    Note over N: redact values
    N-->>M: answer
```

The concepts behind it: [Where secrets live](../../start/fundamentals/where-secrets-live.md).

## Explore secrets

<CardGrid :cols="3">
  <Card title="Give a server its token" href="/control/secrets/give-a-server-its-token">
    Paste a token for an MCP server or a plugin, or pick one you keep.
  </Card>
  <Card title="Connect Vaultwarden" href="/control/secrets/connect-vaultwarden">
    Mirror one collection, with an account that can read only that.
  </Card>
  <Card title="Manage secrets from the terminal" href="/control/secrets/manage-secrets">
    List, set, point and remove secrets with nocturn secret.
  </Card>
  <Card title="Secrets reference" href="/control/secrets/reference">
    Targets, sources, files, settings and the private-connection rule.
  </Card>
  <Card title="Troubleshooting" href="/control/secrets/troubleshooting">
    A refused value, a locked vault, an item without a host.
  </Card>
</CardGrid>

## Related

- [SSH](../ssh/index.md): SSH keys are secrets too
- [Permissions](../permissions/index.md)
