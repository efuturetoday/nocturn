# Getting started

In this tutorial you install nocturn, pair your phone with it and approve the first thing it wants
to do. It takes about fifteen minutes; you need a computer that stays on, an OpenAI-compatible
model endpoint with an API key, and a phone on the same Wi-Fi.

> [!TIP]
> No server yet? Open the app and tap **Look around with sample data**. Demo mode runs on the phone
> alone, with sample chats, widgets and approvals.

## 1. Get the daemon

From the [releases page](https://github.com/efuturetoday/nocturn/releases), download the newest
release whose title starts with `v`, as `nocturn_<version>_<os>_<arch>.tar.gz`, and unpack it into a
folder of its own:

```sh
mkdir ~/nocturn && cd ~/nocturn
tar -xzf nocturn_0.4.0_linux_amd64.tar.gz
./nocturn version
```

You should see a line such as `nocturn v0.4.0`. (With Go: `go build ./cmd/nocturn` in a clone. If
macOS refuses a downloaded binary: `xattr -d com.apple.quarantine nocturn`.)

## 2. Point it at a model

Create `.env` in the same folder. The address goes **without** `/v1`; nocturn adds it.

```ini
OPENAI_BASE_URL=https://llm.home.example
OPENAI_API_KEY=your-key-here
OPENAI_MODEL=your-model-id
```

## 3. Start it

```sh
./nocturn serve
```

Among the first log lines you should see the pairing code, valid for five minutes:

```text
INF [serve] nothing paired yet — enter this code in the app or the web UI; `nocturn pair` mints a new one any time code=482913 validFor=5m0s
```

`./nocturn pair` in a second terminal prints a fresh one. The data lands in `./nocturn-data/`.

## 4. Pair the app

Install it: on iPhone from the [TestFlight public beta](https://testflight.apple.com/join/TdMWnxYF),
on Android from [the newest APK](https://efuturetoday.github.io/nocturn/android/), which downloads
`nocturn_<version>.apk` of the newest release whose title starts with `mobile:`.

Open it. Under **On this network** you should see `nocturn @` and your computer's name (allow
local-network access if asked; otherwise tap **Enter address** and type the computer's IP address,
port `8080`). Tap **Connect** and type the six digits. You should now see the start page with
**Ask nocturn** at the bottom.

## 5. Ask for something that reaches out

Type `What is the title of the page at https://example.com?` and send it.

When the model wants to fetch the page, the turn stops and a sheet slides up: **Read from
example.com?**, with **Tool** `http_read`, **Target** `example.com`, **Remember** set to **Once**,
and **Deny** and **Hold to allow**.

## 6. Approve it

Hold **Hold to allow** until the bar fills (a second and a half). The sheet closes, the call
appears in the chat, and the answer follows: the title is "Example Domain".

Because you chose **Once**, the next request to `example.com` asks again. That is the whole idea:
nocturn works on its own, and asks you before it reaches out or changes something.

## Next

- [A quick tour](tour.md) of everything else.
- [How to reach nocturn from outside your home network](how-to/reach-nocturn-from-outside.md).
- The [command line](reference/cli.md) and [configuration](reference/configuration.md).
