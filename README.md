<div align="center">

<img src="mobile/public/icon.svg" alt="" width="96">

# nocturn

**Works through the night. Asks before it acts.**

</div>

nocturn is a self-hosted assistant you can trust with your house, your servers and your mail,
because it asks you on your phone before it does anything that matters.

<p align="center">
<img src="docs/images/app-home.webp" alt="The app's Home screen in demo mode: live widgets for fuel prices, the temperature and train departures, and a box to ask nocturn." width="280">
&nbsp;&nbsp;
<img src="docs/images/app-approval.webp" alt="An approval in the app: an agent asks to write to a backup folder; the person can deny it or hold the button to allow it." width="280">
</p>

> [!WARNING]
> Alpha software: the app, the protocol and the features still change.

## Why it is safe

- **Every tool call passes a permission tree**, decided per tool, per target (a host, a path, an
  address, a server) and per caller. What reaches out or changes something asks by default; you
  allow it by holding a button in the app.
- **Secrets never reach the model.** They stay in an encrypted vault or your Vaultwarden; nocturn
  adds a value to a request at the boundary, only for its own host, and scans for leaks both ways.
- **Extensions declare what they reach.** A plugin gets the tools, hosts and secrets its manifest
  names, which you review before installing, and nothing else. Its code runs in a WebAssembly sandbox.

## Quickstart

1. Download the archive for your system from the
   [latest release](https://github.com/efuturetoday/nocturn/releases/latest) and unpack it (or
   `go build ./cmd/nocturn`; or the image `ghcr.io/efuturetoday/nocturn`).
2. Point it at an OpenAI-compatible endpoint in a `.env` beside it:
   `OPENAI_BASE_URL=https://llm.home.example` (without `/v1`), `OPENAI_API_KEY=…`, `OPENAI_MODEL=…`.
3. Run `./nocturn serve` and note the pairing code in its log.
4. Install the app ([TestFlight](https://testflight.apple.com/join/TdMWnxYF) on iPhone, the
   [newest APK](https://efuturetoday.github.io/nocturn/android/) on Android), pick your server and
   enter the code.
5. Ask something that reaches the web, and hold to allow it.

No server yet? Tap **Look around with sample data** in the app.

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

## Documentation

[Getting started](docs/getting-started.md) · [A quick tour](docs/tour.md) ·
[How it works](docs/how-it-works.md) · [All docs](docs/README.md) ·
[Examples](examples/) · [Contributing](CONTRIBUTING.md) · [Security](SECURITY.md)

## License

[Apache-2.0](LICENSE).
