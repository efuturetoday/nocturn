# Plan: one block, live or fixed, in any place (harmonising rich output and widgets)

Status: planned with the owner, decided as ADR-40; steps 1 and 2 are built, and the first half of
step 4 (Home's order and sizes) is built ahead of step 3 (ADR-40's "Realized so far"). It extends
ADR-33 (blocks) and ADR-37 (extension points), replaces ADR-38's `widget_*` tools and moves its
acceptance from each widget to the definition, keeping its engine.

## Why
Today there are two halves that do not meet. The assistant shows **blocks** in a chat (chart, table,
diagram, page): data fixed, a snapshot with versions. A **widget** is a source (a tool call, a
refresh, a mapping) drawn as a view with controls, but it lives only on the home panel, and the
assistant cannot show one in the conversation. A chart already is both (`widget/view_chart.go` hands
the show tools' chart block to the same renderer). The owner wants: the assistant shows live things in
the chat; the ones that matter for a while (a parcel on its way) stand on Home or in a work item for
their lifetime; and the owner is asked once, not every time.

## The model
A block is one thing; what differs is what it shows, where its data comes from, and where it stands.

1. **View** (what is drawn): one registry of kinds — `chart`, `table`, `diagram`, `html` (today's
   show kinds) and `stat`, `list`, `countdown`, `status` (today's widget views). One renderer each,
   used by every place.
2. **Data**: *fixed* (the body is in the block, as `show_*` does today) or *live* (a **definition**:
   ADR-38's source + refresh + mapping + view + controls; its newest frame is the body). The model
   never reads a refresh's answer: results never reach the transcript or arguments.
3. **Place**: a chat message, a work item, Home. A block may stand in several; pinning adds a place,
   it never copies.

A **watch** stays a source without a view, with a condition and actions; it may take its source from
a definition.

## A definition declares what it needs, and is accepted once
The definition says, as data, everything the owner decides on:

- **calls**: its tools, and for each parameter that reaches a target the values it may take (fixed,
  a control's options, the household's places). A parameter that reaches no target (a tracking
  number, a station id for a plugin tool whose target is its host) may be free.
- **refresh**: how often at most (the shortest interval), and whether it may refresh in the
  background or only while someone looks.
- **places and lifetime**: where it may stand — `chat` (only in a conversation, while watched: the
  next trains), `item` (lives with a work item: a parcel), `pinned` (Home, until removed or a date:
  the cheapest fuel).

**Accepted once.** A plugin's templates are reviewed with the plugin at install, on the same sheet as
its tools, hosts and profile fields; an update that changes a template's request asks again at the
update, never later. A definition the assistant writes itself is reviewed the first time it is shown
(the request sheet, once), and never again for that definition. After that nothing asks: the
assistant shows it in any chat, creates an item with it, pins it to Home, and the refreshes run,
all within what was accepted. Only a call outside it asks: another tool, another target, a shorter
interval, a place it did not declare. A new version whose request is unchanged keeps the acceptance.

**Why this is safe without asking again:**
- **Its own holder, not the chat's.** Every live block runs under its definition's column
  (`widget:<plugin>/<template>`, or `widget:<name>` for one the assistant wrote), in a chat as on
  Home. A live block never borrows a chat's grants (ADR-38 rejected that), and one definition never
  holds what another does (a fuel template holds only fuel).
- **Read-only sources.** A refresh repeats a call with nobody pressing anything, so a source's tool
  must be declared read-only: built-ins by their spec, plugin tools by `readOnly` in `plugin.json`,
  MCP tools by `readOnlyHint`. Action keys stay a person's press and ask as ever. This is new and
  also tightens today's widgets.
- **Visible and revocable.** Every block the assistant placed says so ("Pinned by the assistant"),
  and removing it is one tap. The definition's column is in the permission tree like any other;
  revoking it stops every block made from it.
- **Bounded cost**: ADR-38's `Limits`, extended: live blocks per chat (16), at most 4 refreshing per
  device at once, every refresh counted in the workspace's 600 calls an hour. A block in a chat
  refreshes only while a device has it on screen, whatever its definition allows.

## Lifetime ends cleanly
Deleting a chat ends its blocks. A pin with `until` (a date or `item:<id>`) is removed when that
passes or the item closes. A definition the assistant wrote with no block left anywhere is deleted
with its column; a plugin's template stays with the plugin. A watch still ends with its item.
Versions: `replaces` works for live blocks as for fixed ones; a pin follows the newest version of its
chain.

## The assistant's tools
- `show_live {template: "<plugin>/<id>", params}` or `show_live {title, definition, replaces?}`:
  a live block in the chat. A chat has it; an agent once accepted; voice never (no screen).
- `pin {block, place: "home" | "item:<id>", until?}`, `unpin {block, place}` and `pins {place?}`
  (what stands where, so "take the fuel widget off Home" finds it): the assistant really pins and
  unpins Home widgets. Within the definition's places no permission is asked.
- **When it pins is advice, not authority.** The prompt note says: pin when the owner asks, or offer
  it in a sentence and pin on a yes; never pin unasked. A plugin says more in the SKILL.md it already
  bundles (`plugin.Loaded.Skill`, instructions without authority): the parcel plugin's says "after
  showing a tracking, offer to pin it to Home until it is delivered". No core code names a plugin's
  habit.
- `watch_create` takes `source` or `block` (that block's definition) and `item`.
- `widget_create`, `widget_update` and `widget_delete` go away.
- The show tools' prompt note gains two lines: prefer a template; a fact worth following goes on a
  work item with a pin, not into memory.

## Wire (one family, `block.*`)
`block.watch {id}` / `block.unwatch` (what a device has on screen), `block.update {id, model, state,
at}`, `block.control`, `block.refresh`, `block.pin`, `block.unpin`, `block.request`, `block.accept`,
`block.list {place}`. The `widget.*` commands become these; app and daemon ship together, so there is
no alias. Plugin install (`extension.install`) carries the templates' requests.

## The app
- One registry, `shared/blocks/registry.ts`, holds every view kind. The widget views move in, and
  `BlockRenderer` gets the widget renderer's `compact`. `shared/widgets` keeps only the controls
  (their own registry) and the request sheet, which the install sheet reuses.
- One shell, `app-block`, draws every block in every place: cap line, view, versions, MORE. A live
  block adds an LED + "LIVE · 12 s ago" (or "as of 14:02"), its controls, and in MORE "Pin to Home",
  "Attach to item", "Source". `widget-card` is `app-block` in compact mode.
- Visibility drives refresh in a chat: an IntersectionObserver sends `block.watch`/`unwatch`.
- **By hand, as before**: Home's "New widget" makes one from a template without the assistant (the
  template picker, then a pin to Home); any live block's MORE has "Pin to Home" / "Unpin"; a Home
  widget's edit sheet removes it. The assistant's tools and the owner's hands do the same thing
  through the same `block.pin`/`unpin`.
- Home's panel lists the pins of place `home`. A work type's layout gains the fixed block `live`,
  which draws the item's pinned blocks.

## Steps (each its own branch onto integrate2, each green on its own)
1. **One registry, one shell** (app only, no behaviour change): widget views become block kinds,
   `app-block` draws compact with controls, Home uses it. Done when Home looks and works as before
   and `shared/widgets` has no view of its own.
2. **Definitions declare, accepted once**: read-only on built-ins, `plugin.json` and MCP; a
   definition's calls, refresh, places and lifetime as data; one holder per definition; template
   requests in the plugin install review; the three catalog plugins declare theirs. Done when a
   source on `http_write` is refused, and installing `fuel-prices` asks once for everything its
   template will ever call.
3. **Live in the chat**: `show_live` (templates and own definitions), `block.watch`/`update`, the LED
   and age line, the frozen state, the terminal line, the docs page, the prompt note. Done when
   "When does my train go?" shows departures that update while watched, with no question asked
   after the plugin's install.
4. **Places and pins**. *First half done:* Home is an ordered list of pins (widget and size: `small`,
   `wide`, `tall`, each view kind declaring its own) kept beside the widgets, `widget.layout` arranges
   it, the app's arrange mode (drag handle, size choice, Remove, Done; Move up/down in the menu) and
   `widget_create`/`widget_update`'s `size`. *Still to do:* a pin gains `block`, `place`, `until` and
   `by` (Home's list becomes place `home`'s, `widget.layout` becomes `block.arrange`), `pin`/`unpin` and their wire, `until`, a pin follows its version chain, Home
   lists pins, the item layout block `live`, "Pinned by the assistant", the `widget_*` tools removed,
   and today's `widgets.json` migrated (each widget becomes a definition with its acceptance kept,
   pinned to Home). Done when the assistant pins a block to Home without asking, it appears there,
   and it leaves at its `until`.
5. **The parcel, end to end** (the example already planned in `next-rounds.md`): a read-only
   `parcel_status` plugin tool with a template of places `chat`, `item` and `pinned`, a work type
   "parcel" with a status timeline, a SKILL.md that has the assistant offer the pin, and the flow
   (`show_live` → item → on a yes, pin to Home until the item closes → watch with a push on "out for
   delivery"/"delivered"). Done when one real tracking number goes from
   the chat to a delivered item with nothing left behind and no question after the install.

Each step ships its docs: ADR-40 (step 1 opens it, each step adds its "Realized in"),
`architecture.md`, the a-spec (live LED, age line, states), and the guide "Contribute a widget",
which becomes "Contribute a live block template".

## Decided with the owner
- Acceptance belongs to the definition, once (at install for a template), not to each block or place.
- Widgets may be pinned to Home, and the assistant pins and unpins them with its tools. It offers a
  pin in conversation (a plugin's skill says when) and pins on a yes or when asked.
- The owner still pins, unpins and makes widgets from templates by hand, without the assistant.

## Assumed (proposed to the owner, not yet confirmed)
- A live block in a chat refreshes only while it is on screen (a cost rule; its rights are its
  definition's either way).

## Still open
- The UI word: "Widget" for what is pinned (Home keeps its section name), "LIVE" on the block.
- Which carrier API step 5 uses (DHL's needs a key; a multi-carrier service may need one too).
