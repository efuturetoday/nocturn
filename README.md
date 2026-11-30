<div align="center">

<img src="mobile/public/icon.svg" alt="" width="96">

# nocturn

**Your secure personal AI assistant.**

One small binary on your own machine. It works with your tools, and asks your phone before it
reaches out or changes anything.

### [Read the documentation →](https://efuturetoday.github.io/nocturn/)

<table align="center">
<tr>
<td align="center"><picture>
<source media="(prefers-color-scheme: dark)" srcset="docs/public/images/home-dark.webp">
<img src="docs/public/images/home-light.webp" width="200" alt="Home with live widgets: Cheapest fuel, Temperature now and Departures.">
</picture></td>
<td align="center"><picture>
<source media="(prefers-color-scheme: dark)" srcset="docs/public/images/approval-dark.webp">
<img src="docs/public/images/approval-light.webp" width="200" alt="An approval: Add a DNS entry on fw.home.example?, with Remember, and Deny beside Hold to allow.">
</picture></td>
<td align="center"><picture>
<source media="(prefers-color-scheme: dark)" srcset="docs/public/images/inbox-dark.webp">
<img src="docs/public/images/inbox-light.webp" width="200" alt="The Inbox: drafts, a question and approvals waiting, each with a Review key.">
</picture></td>
<td align="center"><picture>
<source media="(prefers-color-scheme: dark)" srcset="docs/public/images/permissions-dark.webp">
<img src="docs/public/images/permissions-light.webp" width="200" alt="The permission tree on a phone: the Chat column with what is allowed, asked and off.">
</picture></td>
</tr>
<tr>
<td align="center">Home</td><td align="center">Approvals</td><td align="center">Inbox</td><td align="center">Permissions</td>
</tr>
</table>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/public/images/permissions-matrix-dark.webp">
  <img src="docs/public/images/permissions-matrix-light.webp" width="720" alt="The permission tree on a desktop: one row per place, columns for Chat, Voice, agents and devices.">
</picture>

</div>

> [!WARNING]
> Alpha software: the app, the protocol and the features still change.

## What it does

- **Chats** with charts, tables, pictures and voice notes, the same on your phone, a browser and the
  terminal.
- **Works with your things:** files, the web, your mailbox, SSH to your servers, MCP servers and
  plugins from a signed Library.
- **Works on its own:** agents on a schedule, watches that tell you when something changes, live
  widgets on Home.

## Why it is safe

- **Every tool call passes a permission tree**, per tool, per target and per caller. What reaches out
  or changes something asks you, and you allow it by holding a button.
- **Secrets never reach the model.** They stay in an encrypted vault or your Vaultwarden; nocturn adds
  a value on the way out, only for its own host, and scans for leaks both ways.
- **Extensions are sandboxed.** Plugins run as WebAssembly and get only the tools, hosts and secrets
  their manifest names.

## Quickstart

Put your model endpoint into `.env` (the address without `/v1`):

```ini
OPENAI_BASE_URL=https://llm.home.example
OPENAI_API_KEY=your-key-here
OPENAI_MODEL=your-model-id
NOCTURN_MASTER_PASSPHRASE=a-long-passphrase
```

Then start the daemon from the [newest release](https://github.com/efuturetoday/nocturn/releases)
and note the pairing code it logs:

```sh
./nocturn serve
```

Or run the container image, published from the release after 0.4.0 on
([Docker guide](https://efuturetoday.github.io/nocturn/run/docker)):

```sh
docker run -d --name nocturn -p 8080:8080 -v nocturn-data:/data/nocturn-data \
  --env-file .env ghcr.io/efuturetoday/nocturn:latest
docker exec nocturn nocturn pair
```

Install the app, tap **Connect** and type the code. To look first, try the
[demo in your browser](https://efuturetoday.github.io/nocturn/demo/), or tap **Look around with
sample data** in the app.

<table>
<tr>
<td align="center"><img src="docs/public/qr/testflight.png" width="140" alt="QR code for the TestFlight public beta"></td>
<td align="center"><img src="docs/public/qr/android.png" width="140" alt="QR code for the newest Android APK"></td>
</tr>
<tr>
<td align="center"><a href="https://testflight.apple.com/join/TdMWnxYF">TestFlight</a></td>
<td align="center"><a href="https://efuturetoday.github.io/nocturn/android/">Android APK</a></td>
</tr>
</table>

## More

**[Documentation](https://efuturetoday.github.io/nocturn/)** ·
[Getting started](https://efuturetoday.github.io/nocturn/start/getting-started) ·
[Examples](examples/) · [Contributing](CONTRIBUTING.md) · [Security](SECURITY.md) ·
[Apache-2.0](LICENSE)
