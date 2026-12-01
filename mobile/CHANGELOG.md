# Changelog

## [0.6.0](https://github.com/efuturetoday/nocturn/compare/mobile-v0.5.0...mobile-v0.6.0) (2026-12-01)


### Features

* a glyph is any lucide icon, named by the template ([#119](https://github.com/efuturetoday/nocturn/issues/119)) ([4343b76](https://github.com/efuturetoday/nocturn/commit/4343b76402ea87c591e81bd12ac4036c2d527d92))

## [0.5.0](https://github.com/efuturetoday/nocturn/compare/mobile-v0.4.0...mobile-v0.5.0) (2026-11-30)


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

## [0.4.0](https://github.com/efuturetoday/nocturn/compare/mobile-v0.3.0...mobile-v0.4.0) (2026-09-20)


### Features

* one tree for everything installed ([#62](https://github.com/efuturetoday/nocturn/issues/62)) ([40e08e4](https://github.com/efuturetoday/nocturn/commit/40e08e4167647382fb9f465fa7b4fedb7f87f07c))


### Bug Fixes

* **mobile:** show the demo, stop faking a scan the browser cannot do ([#32](https://github.com/efuturetoday/nocturn/issues/32)) ([c3dd89b](https://github.com/efuturetoday/nocturn/commit/c3dd89bac29137a08ab2050e74d1f546eeb2039a))

## [0.3.0](https://github.com/efuturetoday/nocturn/compare/mobile-v0.2.0...mobile-v0.3.0) (2026-08-14)


### Features

* a library every daemon has, with signed plugins in it ([#28](https://github.com/efuturetoday/nocturn/issues/28)) ([0f925a8](https://github.com/efuturetoday/nocturn/commit/0f925a89c016ffb55f44e2e732baa1693a3a2037))
* manage workspaces, skills and MCP servers without restarting ([#23](https://github.com/efuturetoday/nocturn/issues/23)) ([77ef514](https://github.com/efuturetoday/nocturn/commit/77ef51407cbbd2c941c135495a153351e0a03f2c))

## [0.2.0](https://github.com/efuturetoday/nocturn/compare/mobile-v0.1.0...mobile-v0.2.0) (2026-08-09)


### Features

* **mobile:** side menu shell and galaxy hero ([6481274](https://github.com/efuturetoday/nocturn/commit/64812740b19136dd711ce851d91efadd466c0b89))
* **mobile:** side menu shell and galaxy hero ([caab805](https://github.com/efuturetoday/nocturn/commit/caab8059a7a79b4d6249faddd4887b5dc4becff4))


### Bug Fixes

* **mobile:** address review findings ([d24f64b](https://github.com/efuturetoday/nocturn/commit/d24f64b4e4e698776bbc530df3ecf8c1c21e9c3e))
* **mobile:** keep server.url out of the committed config ([a9f2861](https://github.com/efuturetoday/nocturn/commit/a9f28612eecdade0816b46eaecb7fa22841b34eb))
