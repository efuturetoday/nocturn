# Next rounds (agreed with the owner)

Status note for whoever picks this up. Each round lands on `integrate2` as its own branch.

## On integrate2
Work items (ADR-32) with typed items, collections, parked drafts, the mini-chat and revisions; rich
output (ADR-33) with block versions and tap readouts; image generation (ADR-34); SSH (ADR-35); the
pager (ADR-36); widgets, watches, plugin settings and the household profile (ADR-37/38/39) with the
three catalog plugins; a message's context apart from the owner's words; the architecture guard
(`internal/archtest`, `npm run lint:imports`); the page layering and transition, `Navigator`, and the
design polish recorded in `.agents/docs/app-design/a-spec.md`.

## Extensibility as nocturn's claim
Daemon core (ADR-37, ADR-38, ADR-39) (ADR-37, ADR-38, ADR-39): the widget engine and its registries,
watches, the plugin.json extension points (widgets, settings, profile), the household profile, the
wire (`widget.*`, `profile.*`). The app half on `feat/widgets-app`: the front panel on the start page
(`features/home/widget-panel.ts`; its views are block kinds in `shared/blocks`, drawn by `app-block`, and its controls in `shared/widgets`), request review, the template
picker, the one form renderer (`shared/form`), plugin settings (`plugin.settings`,
`plugin.configure`), the household profile page, the three catalog plugins (`fuel-prices`,
`db-departures`, `open-meteo`, signed with the catalog key) and the guide
(`docs/.../guides/contribute-a-widget.md`). Still to come: the push hook wired to MCP resource
subscriptions, a parcel-tracking watch as the watches' example (a `parcel_status` plugin tool, a
"parcel" work item and a watch on it), watches in the app, iOS widgets.

A principle ADR: every capability comes through a declared extension point in a manifest, with no app
code per extension, and every call goes through the permission tree. Extension points: tools and
targets, secrets, widgets, settings, profile values, chat views, device tools.

1. **Widgets.** A widget is a description, not code: a source (any tool call with fixed arguments),
   a refresh (interval with an optional time window, or push from MCP resource subscriptions), a
   mapping of the answer to a fixed view model, a view from a small fixed set (stat with trend, list,
   countdown, status, chart via the rich-output renderer), and controls (segments, parameter pickers,
   a drill-in detail, action keys that call a tool through the tree). A widget runs under its own
   holder `widget:<name>`, which starts with nothing; the owner grants what it calls when it is
   created. The assistant creates widgets with `widget_create`, confirmed like an agent request. The
   daemon broadcasts `widget.update`. Widgets show on the home front panel and inside work items
   (e.g. travel time to the dentist an hour before). Later: iOS widgets and Live Activities.
   Community: a plugin declares widget templates in `plugin.json` (parameters, source, mapping, view,
   controls, refresh); custom views only in the rich-output sandbox; distributed through signed
   catalogs (more catalogs by URL, each with its own key); the catalog build validates templates; a
   guide "Contribute a widget".
   First plugins: fuel prices (Tankerkönig, free key from creativecommons.tankerkoenig.de, the owner
   enters it; demo data in demo mode), train departures (v6.db.transport.rest, no key), weather
   (Open-Meteo, no key; interactive: hours/days, place).
   **Watches** (the same engine without a view): a source plus a refresh plus a condition on the
   mapped value ("status changed", "below 1.65 €", "delay > 5 min") plus an action (update a work
   item, add a line to its history, notify, create an item). Background jobs are nocturn's, not the
   plugin's: the scheduler runs the tool call under the watch's own holder (`watch:<name>`, starts
   with nothing). A plugin only needs a plain tool (e.g. `parcel_status {carrier, number}`); push
   (webhooks, MCP subscriptions) is an optional optimisation a plugin may declare. Example: parcel
   tracking — the assistant creates a "parcel" item (type with a status timeline layout) and a watch
   on it; every change lands in the item and, for "out for delivery" / "delivered", as a push. A watch
   ends with its item.
2. **Plugin settings.** A settings schema in `plugin.json`; the extension page renders a form from it
   (the terminal already has `nocturn config`).
3. **Household profile.** Named places (home, work, any named place), language, units, time zone,
   edited in Settings. A plugin declares which profile values it uses; the owner grants them at
   install. The assistant asks when a value is missing and proposes values from memory; `profile_set`
   is a tool in the tree, Ask by default. Plugins read the profile, never memory.

## Queue agreed with the owner (in order of what unblocks what)
- ~~**Library as a shop**~~ — done on `feat/library-shop`: search always visible, shelves as chips
  (`library.Categories`), a Featured shelf, shelves of cards (2 to a phone's line, up to 4 on a
  desktop, `measure="wide"`) with each plugin's widget drawn from its template's `demo` answer by
  `app-block` compact, the kind only a filter of a search; the product page (preview or example,
  what it can do, may reach and needs, publisher, version, signature, Install at the foot); the
  catalog's `category`, `featured`, `pitch`, `publisher`, `example` and per-template `demo`, checked
  by the build. All 24 entries are re-signed (serials bumped), so their pitch,
  publisher and example are vouched for and shown by a remote daemon.
- ~~**What's what in the Library**~~ — done on `fix/library-kinds` (the owner: "you can't see what is
  a skill, a plugin, an MCP server"): every card says its kind first (mark and cap word), the kinds
  are a selector always in view that narrows the shelves, a "What's what" sheet says each once, the
  product page states its kind and meaning, Installed's rows and filter say it the same way (`KINDS`,
  one table in TS for the words; the payload table in Go is still model.md's open row). With it the
  stacked hairlines ("double lines") fixed in the shared blocks: a note or a fact table under a head
  or a row draws no rule of its own. The product page's Chat line for a plugin's tools now says
  Allow, as the daemon's default layer has it (it said Ask).
- **Drawer scrolls as one** (agreed): workspace and destinations scroll away, search sticks at the
  top, Settings stays at the foot. After the page-body round.
- **Chart hover on desktop**: a vertical rule and the values at the pointer; no sheet with one
  value on click; on touch, scrub with a finger. After the Home-arrange round (shared/blocks).
- ~~**Richer widgets**~~ — done on `feat/widgets-rich`: a glance (stat, countdown, status) carries a
  `glyph` (14: the weather's ten with two by night, train, fuel, parcel, alert) and an `ambient`
  (rain, drizzle, snow, storm, sun, fog) from fixed sets (`internal/widget/decor.go`, the app's
  `shared/blocks/glyphs.ts` and `ambiences.ts`), named in the view or chosen by the mapping's new
  `lookup` (a table of the template's words); Open-Meteo's templates map the weather code and day to
  both, fuel and departures carry a glyph; the ambience plays at most 4.8 s, then rests (a-spec,
  Front panel); `/dev/glances` shows both sets.
- **Extension page gaps**: tool descriptions on the permission tree's nodes, which account an MCP
  sign-in is, and sign-out.
- **Extensions hold their connections** (done on `feat/extension-connections`): Accounts, SSH
  hosts, secret sources and the mailbox left Settings. SSH, Mail and each secret-source provider
  (Vaultwarden) are built-in extensions under Extensions → Installed → Built in, each a page that
  lists its connections with add, edit and remove (`features/extensions/built-in/`); an MCP server's
  account was on its own page already. Providers are a registry (`internal/secret/provider`: one file
  each and a line in `registry`, settings and credentials as `internal/form` schemas, the credentials
  private-only), Bitwarden the first; the app draws the form from `secretsource.providers`. The mailbox
  and SSH keys gained a wire (`mail.*`; `secret.create`'s `sshUser`, `sshhost.list`'s `keys`).
  **Left over:** the Library does not list the built-in extensions yet (the Library pages were
  another round's, in flight); removing or editing an SSH key from the app waits for `secret.remove`
  (model.md, Round 2); providers from plugins later, with a stricter grant.
- **The Library lists the built-in extensions**: SSH, Mail and every secret-source provider as
  entries of their own (no install key; "built in", and a link to their page), so the Library is
  every kind there is. Deferred from the connections round, which did not touch the Library pages.
- **Proposed, waiting for the owner**: Automations tabs AGENTS · RUNS (later WATCHES) under the
  name Automations; the permission matrix grouped by holder kind with expandable groups and
  pinned comparisons; outposts (a `nocturn outpost` mode on servers instead of SSH where one can
  install: fixed tools with targets, a local policy, dialling home) as an ADR; TLS in the daemon.

## Live blocks: one block, live or fixed, in any place
Harmonises rich output and widgets: the assistant shows live things in the chat; what matters for a
while stands on Home or in a work item for its lifetime. Plan and steps: `live-blocks-plan.md`. Comes
before the parcel watch, which becomes its step 5.

## Work item types from plugins and the owner
A second and third source behind `work.Types`: a `workTypes` extension point in `plugin.json` (name,
label, data schema, layout of the registered blocks; one file plus one entry in the points registry,
validated by the catalog build), and types the owner or the assistant defines in the workspace
(`work_type_create`, Ask by default). Such a type uses only the blocks both registries have
(`work.BlockKinds`, the app's `WORK_BLOCKS`): its layout goes through `work.CheckLayout` where it is
read, and a block is app code, so a plugin cannot bring one.

## After that: calendar and contacts
- Device tools: the native app offers `calendar_read`, `contacts_search` (later `calendar_add`) from
  EventKit and Contacts to the daemon, granted in the tree per calendar; data leaves the phone only
  per query; native app only.
- CalDAV/CardDAV as a plugin for unattended use (iCloud app password, Google OAuth, Nextcloud), with
  credentials as secret nodes.
- Birthdays: synced daily into recurring work items with a reminder; the mini-chat drafts a message.

## Open with the owner
- Satellite firmware: build locally after freeing Docker images, or push and let CI build; then the
  15-point checklist on the board.
- Top up OpenRouter (audio needs $0.50 balance) and/or Gemini credits.
- `xhigh` effort: keep or drop.
- OPENAI_BASE_URL: accept a URL that already ends in /v1.
- Push and PR `integrate2` → `main`, homelab rollout.
- The catalog key was rotated: the first key's private half could not be found, so a second key
  (`library.signingKeys`) signs every entry; its private half is kept outside the repository. Drop the
  first key a release from now. Enter a Tankerkönig key.
- The `cc-skills-golang` review skills the commit gate names are not installed in the agent sessions.

## Known open
- `push.service.spec` failed twice under heavy parallel load and passes alone; not yet looked into.
- The HTML sandbox's guard is code inside the frame, not a browser boundary (ADR-33 lists it as a risk).
- The SSH tool assumes a POSIX `sh`-compatible login shell on the remote (ADR-35).
- The drawer rows: `n-row nav` is set by hand; an implied `nav` for navigating rows is not built.
