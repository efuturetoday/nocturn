# How to reach nocturn from outside your home network

This guide lets you use nocturn away from home, through a VPN or an HTTPS reverse proxy, from the
phone app and a browser, and pair another phone or a browser. It assumes `nocturn serve` runs at home and one phone is paired
([Getting started](../getting-started.md)). nocturn has no cloud service and no TLS of its own; you
bring the VPN or the proxy.

## Through a VPN (phone and browser)

1. Set up a VPN that ends in your home network, for example WireGuard on your router.
2. On the phone, connect the VPN, open the app, tap **Enter address** and type the daemon's home IP
   address and port (8080 by default).

Everything works as at home. Typing a secret value (a token, a password) works only if the VPN hands
out a private address (`10.x`, `172.16-31.x`, `192.168.x`); a range such as `100.64.0.0/10` does not
count, and the app then shows the command to run on the machine instead.

## Through an HTTPS reverse proxy (phone and browser)

1. Run a reverse proxy on the same machine as nocturn that serves TLS for a name such as
   `nocturn.home.example` and forwards to `http://127.0.0.1:8080`, WebSocket upgrades included. Use a
   certificate the phone trusts (for example from Let's Encrypt); the app refuses a self-signed one.
2. Have it send `X-Forwarded-Proto: https`, so nocturn knows the outer hop was encrypted.
3. Allow the name, in `.env` or the environment, and restart nocturn:

   ```ini
   NOCTURN_HOSTNAMES=nocturn.home.example
   ```

4. In the app, tap **Enter address** and type `https://nocturn.home.example`. The port becomes 443,
   and the sheet says it connects with TLS to `wss://nocturn.home.example/ws`. A host with port 443
   means TLS too; any other address without `https://` connects with plain `ws://`, as at home.
5. In a browser, open `https://nocturn.home.example/`. Pair either one as below.

To expose only nocturn's MCP endpoint, publish `/mcp` and nothing else.

## Pair another phone or a browser

1. On the new device, connect to the daemon. A browser opened at the daemon's address goes straight
   to pairing.
2. Under **Other way**, tap **Ask** beside **Ask a device that is already paired**.
3. On a paired phone, open the **Inbox**: it shows "... wants to pair" with a six-digit code. Type
   that code on the new device.

Or run `nocturn pair` on the daemon's machine and type the code it prints. With
`nocturn pair --addr https://nocturn.home.example` it prints a link with that address and the code;
open it in a browser, or paste it whole into the app's **Enter address**, which then connects with TLS
and pairs. A browser cannot be woken for approvals, so keep a phone paired.

## Result

The new device opens its start page and is listed under **Settings → Devices**. To take a lost
phone's access back, tap it there and choose **Forget**; it has to pair again.

See also: [How nocturn works](../how-it-works.md) · [`nocturn serve`](../reference/cli.md#serve) ·
[`nocturn pair`](../reference/cli.md#pair)
