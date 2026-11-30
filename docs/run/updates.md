---
type: how-to
---

# Updates

This guide updates the daemon and the app, and says what changes on the way. nocturn does not
update itself and does not check for new releases: you choose when.

## What is released

| Part | Tag | Where |
|---|---|---|
| the daemon | `v0.4.0` | [Releases](https://github.com/efuturetoday/nocturn/releases): `nocturn_<version>_<os>_<arch>.tar.gz` for Linux, macOS and Windows on amd64 and arm64, with `checksums.txt` |
| the container image | `v*`, from the release after 0.4.0 | `ghcr.io/efuturetoday/nocturn:<version>` and `:latest` |
| the Android app | `mobile-v0.4.0` | `nocturn_<version>.apk` on the release; [the newest APK](https://efuturetoday.github.io/nocturn/android/) |
| the iPhone app | `mobile-v*` | [TestFlight](https://testflight.apple.com/join/TdMWnxYF) |
| the satellite firmware | `satellite-v0.1.0` | `nocturn-satellite_<version>.bin` on the release |

The daemon's version is in the app's Home header while it is connected, and `nocturn version` prints
it. The app and the daemon do not check each other's version, so keep both on the newest release.

## Update the daemon

::: code-group

```sh [Docker]
docker compose pull
docker compose up -d
```

```sh [Binary]
# stop the running daemon first
tar -xzf nocturn_<version>_linux_amd64.tar.gz      # replaces ./nocturn
./nocturn version
./nocturn serve
```

:::

Back up `nocturn-data/` first ([Homelab checklist](../start/homelab-checklist.md#back-it-up)). The
data stays where it is; nothing else needs to move.

## What happens at the first start

The daemon carries older files forward by itself, once:

- `grants.json` and `mcp-server.json` of a workspace become rules in `permissions.json`; the old
  files are kept as `.migrated`.
- `reminders.json` becomes work items in `work.json`, the old file kept as `.migrated`.
- A paired device from before device classes is treated as an app.

## Update the app

- **iPhone:** TestFlight offers each new build; install it there.
- **Android:** open [the newest APK](https://efuturetoday.github.io/nocturn/android/) on the phone
  and install it.

## Update an installed extension

An extension from the Library is not updated in place. Remove it on its page and install it again
from the Library; its permissions ask once more where they had been answered.

## Related

- [Docker](docker.md#update)
- [Workspaces](workspaces.md)
