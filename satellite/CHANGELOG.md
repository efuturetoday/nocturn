# Changelog

## [0.2.0](https://github.com/efuturetoday/nocturn/compare/satellite-v0.1.0...satellite-v0.2.0) (2026-12-01)


### ⚠ BREAKING CHANGES

* catalog.json is schema 2, which earlier daemons refuse; `nocturn secret source --org` is now `--organization`; the app and the daemon must be updated together.

### Features

* a documentation site with getting started, a guide per area and a docker how-to ([ce75ddf](https://github.com/efuturetoday/nocturn/commit/ce75ddf288c7206e1ddc00d78dc2a284dcaf7beb))
* every catalog entry is signed with a rotated key; fuel prices, departures and weather are published ([ce75ddf](https://github.com/efuturetoday/nocturn/commit/ce75ddf288c7206e1ddc00d78dc2a284dcaf7beb))
* image generation and editing ([ce75ddf](https://github.com/efuturetoday/nocturn/commit/ce75ddf288c7206e1ddc00d78dc2a284dcaf7beb))
* mail as rich text, sent as plain text and HTML, with attachments sent and received ([ce75ddf](https://github.com/efuturetoday/nocturn/commit/ce75ddf288c7206e1ddc00d78dc2a284dcaf7beb))
* **mobile:** a new design with arrangeable home widgets and approvals by holding a key ([ce75ddf](https://github.com/efuturetoday/nocturn/commit/ce75ddf288c7206e1ddc00d78dc2a284dcaf7beb))
* **mobile:** connect over tls behind a reverse proxy ([ce75ddf](https://github.com/efuturetoday/nocturn/commit/ce75ddf288c7206e1ddc00d78dc2a284dcaf7beb))
* **mobile:** nocturn's mark as app icon, splash screens and favicon ([ce75ddf](https://github.com/efuturetoday/nocturn/commit/ce75ddf288c7206e1ddc00d78dc2a284dcaf7beb))
* **mobile:** pending watches can be reviewed from the inbox and their work item ([ce75ddf](https://github.com/efuturetoday/nocturn/commit/ce75ddf288c7206e1ddc00d78dc2a284dcaf7beb))
* **mobile:** try the app in the browser, a demo build published at /nocturn/demo/ ([ce75ddf](https://github.com/efuturetoday/nocturn/commit/ce75ddf288c7206e1ddc00d78dc2a284dcaf7beb))
* plugin settings and a household profile ([ce75ddf](https://github.com/efuturetoday/nocturn/commit/ce75ddf288c7206e1ddc00d78dc2a284dcaf7beb))
* rich output blocks with versions; charts read by pointer, finger and key ([ce75ddf](https://github.com/efuturetoday/nocturn/commit/ce75ddf288c7206e1ddc00d78dc2a284dcaf7beb))
* secret-source providers as a registry, Vaultwarden first; the vault partitioned by owner ([ce75ddf](https://github.com/efuturetoday/nocturn/commit/ce75ddf288c7206e1ddc00d78dc2a284dcaf7beb))
* ssh with trusted host keys ([ce75ddf](https://github.com/efuturetoday/nocturn/commit/ce75ddf288c7206e1ddc00d78dc2a284dcaf7beb))
* ssh, mail and vaultwarden as built-in extensions holding their connections ([ce75ddf](https://github.com/efuturetoday/nocturn/commit/ce75ddf288c7206e1ddc00d78dc2a284dcaf7beb))
* the library as a shop with shelves, pitches and widget previews ([ce75ddf](https://github.com/efuturetoday/nocturn/commit/ce75ddf288c7206e1ddc00d78dc2a284dcaf7beb))
* the permission tree by holder kind; extension, widget and watch holders reach only their own column ([ce75ddf](https://github.com/efuturetoday/nocturn/commit/ce75ddf288c7206e1ddc00d78dc2a284dcaf7beb))
* widgets and watches; a template is accepted once at install, with glyphs and ambiences ([ce75ddf](https://github.com/efuturetoday/nocturn/commit/ce75ddf288c7206e1ddc00d78dc2a284dcaf7beb))
* work items with typed items, parked drafts, a mini-chat and revisions ([ce75ddf](https://github.com/efuturetoday/nocturn/commit/ce75ddf288c7206e1ddc00d78dc2a284dcaf7beb))
* work items, live blocks, extensions with their connections, and a rewritten app ([ce75ddf](https://github.com/efuturetoday/nocturn/commit/ce75ddf288c7206e1ddc00d78dc2a284dcaf7beb))


### Bug Fixes

* a file that fails no longer stops a knowledge index run ([ce75ddf](https://github.com/efuturetoday/nocturn/commit/ce75ddf288c7206e1ddc00d78dc2a284dcaf7beb))
* a reload brings a mailbox's tools in or out ([ce75ddf](https://github.com/efuturetoday/nocturn/commit/ce75ddf288c7206e1ddc00d78dc2a284dcaf7beb))
* boolean environment variables accept 1/0, true/false, yes/no and on/off ([ce75ddf](https://github.com/efuturetoday/nocturn/commit/ce75ddf288c7206e1ddc00d78dc2a284dcaf7beb))
* cron day-of-week 7 is sunday ([ce75ddf](https://github.com/efuturetoday/nocturn/commit/ce75ddf288c7206e1ddc00d78dc2a284dcaf7beb))
* enroll names a device by its name or id and reports only the device it reached ([ce75ddf](https://github.com/efuturetoday/nocturn/commit/ce75ddf288c7206e1ddc00d78dc2a284dcaf7beb))
* **mobile:** settings shows the workspace's own "for a while", and host-key hints point to extensions › ssh ([ce75ddf](https://github.com/efuturetoday/nocturn/commit/ce75ddf288c7206e1ddc00d78dc2a284dcaf7beb))
* nocturn ls skips dot-folders such as .trash ([ce75ddf](https://github.com/efuturetoday/nocturn/commit/ce75ddf288c7206e1ddc00d78dc2a284dcaf7beb))
