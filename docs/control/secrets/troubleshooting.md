---
type: troubleshooting
---

# Troubleshooting secrets

## The token field is disabled, or saving is refused

The connection is not private, so a value would cross the network in clear. The app shows the
command to run instead. Either connect from the home network, run the command on the daemon's
machine, or reach nocturn over TLS ([Remote access](../../run/remote-access.md)). A VPN counts only
when it hands out a private address; `100.64.0.0/10` does not count.

## Behind a reverse proxy, values are still refused

The daemon believes a proxy's `X-Forwarded-Proto: https` only when the proxy connects from the
daemon's own machine. A proxy on another host, or in another container, is not trusted for that.
Run the proxy on the same machine, or set the value from the home network.

## The log says the vault is locked

```text
vault locked (no master passphrase) — running without host-owned credentials
```

`NOCTURN_MASTER_PASSPHRASE` is not set where the daemon starts. Put it into `.env` or the
environment and restart. If the log says `secret: master locked` instead, the passphrase is wrong:
it must be the one `master.salt` was made with.

## A Vaultwarden item cannot be used

- **No host.** An item without an `https://` URI shows **no destination · cannot be used**. Add the
  URI of the host it belongs to.
- **Not readable.** The source page lists it under **Not readable** with why, for example a newer
  encryption type. Saving the item again in Vaultwarden usually fixes it.
- **Not in the collection.** nocturn reads one collection only. Cards and identities are skipped.

## The source shows Rejected, Locked or Failed

**Rejected** means the API key was refused: check the client ID and secret, then **Replace
credentials**. **Locked** means the account's master password did not open it, or nocturn's own
vault is locked. **Failed** is anything else; the source page says why. A server on `http://` is
refused unless it is on the daemon's own machine, so a Vaultwarden in another container needs its
`https://` address.

## The request was blocked as a leak

```text
secret leak blocked
```

The request carried a stored value, or something shaped like a well-known token, where no secret was
named. That is the scan working. If the model pasted a token into a URL or body, have it name the
secret instead, so nocturn adds the value for its host.

## The model says it cannot see the token

That is by design. The model names a secret by its alias (`as: vault/grafana`); it never receives a
value, and `secret_list` returns names only.
