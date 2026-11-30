# nocturn mobile app: redesign proposal

Companion to `audit.md`. Mock screens are in `mockups/` (`index.html` is the gallery with a light /
dark switch; each `NN-name.html` shows one screen in both themes; `mockups/preview/*.png` are
renders of the gallery). The mocks show structure, hierarchy and wording. They are not final
artwork and use system fonts, because they make no external requests.

## 1. What the app is

Two jobs, in this order:

1. **Answer for the assistant.** Something asks; the owner sees who, what, where and with which
   secret, and answers. This must work from a locked phone in ten seconds and must never be in the
   way of the second job.
2. **Talk to the assistant.** Text, pictures, voice.

Everything else (agents, extensions, permissions, devices) is looking after the household. It
should be easy to find and quiet.

## 2. Information architecture

### What lives where

| Place | Scope | Holds | Replaces |
|---|---|---|---|
| **New chat** (start page) | workspace | composer, what waits for the owner, recent chats | Home hero |
| **Chat** | workspace | transcript, tools, media, model, voice entry | Chat |
| **Inbox** | workspace | waiting approvals, pairing requests, finished runs, fired reminders, past decisions | the blocking overlay as the only place; toasts; the "Pairing requests" card and sheet |
| **Automations** | workspace | Agents and Reminders as two segments; agent detail; runs | Agents, Reminders |
| **Extensions** | workspace | Installed (skills, plugins, MCP servers in one list) and Library as two segments; one detail page | Library page, three Library dialogs, Settings → Skills, Plugins, MCP |
| **Permissions** | workspace | the tree, read by holder or by node; secrets; an agent's request | Settings → Permissions |
| **Settings** | household and app | server, devices, workspaces, accounts, notifications, voice, appearance, timed-grant length | Settings → General, Devices, Workspaces |
| **Voice** | workspace | full-screen mode opened from a chat | new |

### What goes away or merges

- The seven-tab bar in Settings. Settings becomes a grouped list with pushed pages.
- Library as a drawer destination and as a dialog. It is the second segment of Extensions.
- Skills, Plugins and MCP as three lists. One list with a kind filter; the Library already sells
  "plugin + skill" as one thing.
- Reminders as a page of its own. A segment of Automations.
- The workspace switcher in every page header. One switcher at the top of the drawer; pages show
  the workspace as a subtitle.
- The floating "Disconnected" pill. A strip under the header (section 4, StatusStrip).
- `ion-alert` as a form. Forms are sheets.

### Navigation

The drawer stays (an `ion-menu` in an `ion-split-pane`, pinned from `lg` up): it keeps the bottom
edge free for the keyboard and gives the chat history a home. At its top is the workspace switcher,
which scopes everything under it; then New chat, Inbox (with the count of what waits), Automations,
Extensions, Permissions; then the chats with a search field and day groups; pinned at the bottom,
Settings with the server's name and state. Top-level pages carry the menu button and a title. Every
page below a top-level page (agent, run, extension, tree node, device, workspace) is **pushed** and
carries a back button, and on pushed pages the edge swipe goes back while the drawer's edge swipe is
off (bind `ion-menu [swipeGesture]` and `ion-router-outlet [swipeGesture]` to "is this a root
page"). An approval is a sheet over whatever is open and can be put aside into the Inbox; a push
opens the app on that sheet. Voice is a full-screen modal over the chat it belongs to.

Routes (all under `/app`): `chat`, `chat/:id`, `inbox`, `inbox/:id`, `automations`,
`automations/agent/:name`, `automations/run/:id`, `extensions`, `extensions/:id`,
`extensions/add-mcp`, `permissions`, `permissions/node/:path`, `permissions/request/:holder`,
`settings`, `settings/devices`, `settings/devices/:id`, `settings/workspaces`, `settings/accounts`,
`settings/notifications`, `settings/voice`. The wildcard inside `/app` redirects to `/app/chat`,
never to Discover.

## 3. Design system

Calm, legible, the same in both themes. Purple stays the one accent and is used for the primary
action, the selected state and links. Green, amber and grey mean allow, ask and off everywhere and
nothing else. The galaxy artwork stays on the welcome screen only.

### Colour tokens

Defined as `--n-*` in `theme/tokens.css` and mapped onto Ionic's variables (`--ion-background-color`,
`--ion-color-primary`, the step ramp) in `theme/variables.css`, under `:root` for light and
`:root.dark` (class set from the Appearance setting, default follows `prefers-color-scheme`).

| Token | Light | Dark | Use |
|---|---|---|---|
| `--n-bg` | `#f6f5f8` | `#12101a` | page |
| `--n-surface` | `#ffffff` | `#1b1825` | cards, sheets, composer |
| `--n-surface-2` | `#edebf2` | `#262232` | wells, icon tiles, segment track |
| `--n-border` | `#dedae6` | `#322d40` | hairlines |
| `--n-text` | `#1b1723` | `#efedf3` | primary text |
| `--n-text-2` | `#575066` | `#b7b1c4` | secondary text |
| `--n-text-3` | `#827a92` | `#8d8698` | captions, placeholders |
| `--n-accent` | `#6a3fb5` | `#b594ee` | links, selected, icons in accent |
| `--n-accent-fill` | `#6a3fb5` | `#7b4ecb` | primary button, send |
| `--n-accent-soft` | `#eee6fb` | `rgba(145,91,215,.20)` | own bubble, selected nav row, info strip |
| `--n-allow` / `-soft` | `#17704a` / `#e0f3e9` | `#5bcb94` / `rgba(52,178,115,.16)` | allow, connected, done |
| `--n-ask` / `-soft` | `#9a5b00` / `#fbeed6` | `#f0ad4e` / `rgba(238,157,43,.16)` | ask, waiting, guard warning |
| `--n-off` / `-soft` | `#6f6880` / `#eceaf0` | `#9a93a8` / `rgba(141,134,152,.16)` | off, offline, neutral |
| `--n-danger` / `-soft` | `#b93434` / `#fbe6e6` | `#f07a7a` / `rgba(228,88,88,.16)` | deny, forget, failed |

Measured (WCAG contrast against page / card): light `text` 16.2 / 17.6, `text-2` 7.0 / 7.7,
`accent` 6.5 / 7.0, `allow` 5.6 / 6.1, `ask` 5.0 / 5.4, `danger` 5.4 / 5.8; dark `text` 16.2 / 15.0,
`text-2` 9.1 / 8.4, `accent` 7.6 / 7.0, `allow` 9.3 / 8.7, `ask` 9.7 / 9.0, `danger` 7.0 / 6.5. White on
the accent fill is 7.0 (light) and 5.5 (dark). The pill colours on their own soft backgrounds in
light are 4.7 to 5.8. `text-3` is 3.8 / 4.1 in light and 5.4 / 5.0 in dark: use it for captions and
placeholders only, never for anything that must be read to decide.

### Type

Body in the system face, headings and the wordmark in Space Grotesk (already bundled). Six sizes,
no others:

| Name | Size / line | Weight | Use |
|---|---|---|---|
| caption | 12 / 16 | 400 | header subtitle, timestamps |
| footnote | 13 / 18 | 400, 600 for section labels | row second line, notes, pills |
| body | 16 / 22 (chat 16 / 24) | 400, 500 for row titles | everything |
| headline | 17 / 22 | 600 | page title in the header |
| title | 20 / 26 | 650 | sheet question, empty-state title |
| large | 28 / 34 | 700 | welcome, greeting |

Monospace (13.5) only for things the owner might type or match: tool names, hosts, paths, codes.
Sizes in `rem` so Dynamic Type scales them.

### Space, shape, touch

Spacing 4, 8, 12, 16, 24, 32 (the existing `--space-*`). Page gutter 16. Radius 10 for controls,
14 for cards, 22 for sheets and the composer, full for pills. Every tappable thing is at least
44 x 44 pt, including pills that act. One elevation: sheets and the drawer cast a scrim; cards have
a hairline, no shadow.

### The components

Built once in `shared/ui/`, used everywhere. Each is a thin wrapper over an Ionic component.

| Component | Built on | Rule |
|---|---|---|
| **PageHeader** | `ion-header`, `ion-toolbar`, `ion-menu-button` / `ion-back-button` | title + optional subtitle (workspace or context) + at most two actions |
| **Section** and **Row** | `ion-list inset`, `ion-item` | section label outside the card; a row is icon tile, title, one second line, one trailing thing (pill, control or chevron), never three |
| **StatusPill** | plain span (replaces `ion-chip`, `ion-badge`, coloured `ion-note`) | allow / ask / off / accent / danger; hollow means default |
| **Cell** and **CellSwitch** | StatusPill; `ion-segment` | the tree's Allow / Ask / Off, as a pill in lists and a three-way switch where it is edited |
| **Sheet** | `ion-modal` with `breakpoints` | every form and every choice; `ion-alert` only for a yes/no confirmation |
| **HoldButton** | `ion-button` + pointer handling from today's overlay | every allow, in the sheet, the Inbox and voice |
| **StatusStrip** | plain div under the header | offline, demo data, timed grant, pairing request |
| **EmptyState**, **SkeletonRows**, **ErrorNote** | `ion-skeleton-text`, `ion-refresher` | every list has loading, empty, error; empty says what will appear and how |
| **Composer** | `ion-footer`, `ion-textarea autoGrow` | text up to six lines, attach, model chip, dictate, send or voice |
| **ToolLine** | button + Sheet | one sentence of what a step did; opens the detail |

Destructive actions live on the detail page of the thing, behind one `ion-alert` confirmation.
Lists carry no red text buttons.

## 4. Screens

Each entry: the mock, what it is for, the design, what it builds on, what it needs from the daemon.

### Start

**Welcome** (`01-welcome.html`). Finds the server. A sentence that says what the phone is for, the
servers found as cards, "Still looking…" as a row with words, then two real buttons: Enter address
(a Sheet with labelled host and port) and Look around with sample data. No connection pill here.
`ion-content`, `ion-list inset`, `ion-button`.

**Pair** (`02-pair.html`). A pushed page, not a half sheet. Names the server by its name and
address, asks for the six digits, says where they are and how to get new ones, offers the other way
("ask a device that is already paired"). The four states of today's `PairPage` stay. Errors in the
owner's words: "Could not reach homelab. Is this phone on the same Wi-Fi?" `ion-input-otp`.
After pairing: one page that asks for notifications with the reason ("so an approval can reach you
when the app is closed"), then the start page.

### Chat

**New chat** (`03-home.html`). The empty chat. The composer is at the bottom, where it is in every
chat. Above it a greeting, a card of what waits (approvals first, then finished runs), and the last
few chats as chips. With nothing waiting the card is absent. The header's inbox button carries the
count.

**Drawer** (`04-drawer.html`). As described under Navigation. A chat row shows a state line instead
of a preview when it has one ("Waiting for your approval", "Working…"). Long-press or swipe on a
chat: rename, delete (needs `chat.rename`, `chat.delete`).

**Chat** (`05-chat.html`). The owner's message is the only bubble; the assistant's text sits on the
page at full measure. Thinking is shown while it happens as one dim line ("Reading the compose
file…") and folds away when the answer starts; it stays reachable from the tool sheet. Tool work is
one **ToolLine** per group of steps, written as a sentence ("Read immich.app, github.com · listed 6
stacks"), which opens a half-height Sheet with today's input/output accordions. A step that waits
for the owner is an amber ToolLine that reopens the approval. A timed grant shows as a StatusStrip
while it runs, with "End now" behind it. Long-press a message: copy; on the last answer: retry. A
stopped or denied turn leaves a grey line saying so. Header: title, "workspace · model, effort" as
subtitle, voice, new chat. Markdown: `breaks: false`.

**Media** (`05-chat.html`, `06-attach-model.html`). Plus opens an `ion-action-sheet`: Take photo,
Choose photos, Choose file (`@capacitor/camera`; in the browser an `<input type=file accept=image/*
capture>`). Picked images wait in a tray above the text, each with a remove mark and an upload ring;
a failed upload turns the ring red with "Retry". In the transcript, images sit above the message
that sent them: one image up to 260 px wide, two side by side, more as a 2 x 2 grid with "+3". Tap
opens a full-screen viewer (`ion-modal`, pinch to zoom, swipe down to close). Images the assistant
returns render the same way on its side. Needs: an upload endpoint or binary frames, image refs on
`ChatSubmit` and on message views, thumbnails from the daemon.

**Model and effort** (`06-attach-model.html`). A chip in the composer shows the current choice
("Standard · medium"). It opens a Sheet: the models the daemon offers as a radio list with one line
each, effort as a three-way segment with what it means ("how long it may think"), and a switch "Use
for new chats too". The choice is per chat, shown in the chat's subtitle, and can change between
messages; an agent has the same two rows on its detail page. Needs: `model.list`, model and effort
on `ChatSubmit` or a `chat.configure` command, both on the chat's metadata.

### Approvals

**Approval sheet** (`07-approval.html`). One question at a time; "1 of 2" when more wait. Top to
bottom:

1. Who asks, as a pill: "Chat · Install Immich", "Agent · backup", "Voice", "Remote ·
   claude-desktop", "weather's own code".
2. The question as a sentence in the owner's words: "Add a DNS entry on fw.home.example?" Composed in
   the app from tool and target, with a per-tool phrase table and the fallback "Use `tool` on
   `target`?".
3. The facts: tool, target, secret ("sent only to fw.home.example; the assistant never sees it"), and
   the request in one line with "show all" for the arguments.
4. The guard's warning, if any, as an amber note headed "Check this." with the guard's sentence. It
   never disables an answer; it sits directly above them. When a warning is present the hold time
   doubles.
5. How long, as one radio group: **Only this time** (default), **For 2 hours, in this chat**,
   **Always, in every chat**. A wider pattern is a fourth line under "Always" ("…and every host in
   *.home.example"), never a separate orange button. A locked node shows "Always" disabled with the
   reason. For an agent's ask the choices are "Only this time" and "Always, for this agent".
6. **Deny** (a tap) and **Hold to allow** (the existing rule).

"Later" folds the sheet away; the question stays in the Inbox, the chat row and the header's inbox
count, and the turn stays parked. The sheet returns by itself only for a question from the chat on
screen. `ion-modal` as sheet with `canDismiss` true through "Later" only. Needs on
`approval.request`: holder, tool, secret alias, arguments or a summary, guard note, lock flag,
recall `timed` with its duration, and the time the request lapses if it does.

**Inbox** (`08-inbox.html`). Two segments. *Waiting*: approvals with holder and age, each opening
the sheet; pairing requests with their code. *Recent*: finished runs, fired reminders, and decisions
("Allowed once: http_write api.github.com · 08:14"), each leading to its chat or its tree node. A
decision row offers "Undo" where there is something to undo (a remembered allow). Needs: a
`notification.list` with read state, and a decision log (`approval.history`); until the daemon has
them, Recent holds what this session saw.

**From a push** (`09-push.html`). The notification text names holder, tool and target. It has no
action buttons, by design. A tap deep-links to `/app/inbox/:id`; the app shows that sheet as soon as
the socket is up and, until then, a full-screen "Connecting to homelab…" with the question's text
from the push greyed underneath, so the owner sees what is coming. If another device answered first,
the Inbox says "Answered on MacBook browser".

### Voice

**Voice mode** (`10-voice.html`, `11-voice-approval.html`). Opened from the chat header or the
composer's right button when the field is empty. Full screen, the chat's transcript continues
underneath it and is what the owner returns to.

| State | Orb | Label |
|---|---|---|
| Listening | large, swells with the microphone level, two soft rings | Listening |
| Thinking | smaller, dimmer, rotating highlight | Thinking |
| Speaking | large, pulses with the output level | (none; the transcript speaks) |
| Waiting for approval | still, amber, a hard ring | Waiting for your approval |
| Muted / connection lost | grey, still | Muted · tap to speak / Reconnecting… |

The transcript shows the last three lines, the owner's in grey, the words still being recognised
lighter. Three controls: mute, keyboard (closes voice, keeps the chat), end. An approval appears as
a card with Deny and Hold to allow; a spoken yes does nothing, and the subtitle says so. With
reduced motion the orb changes ring width and colour instead of size. `ion-modal` full screen; orb
as CSS transforms driven by an `AnalyserNode` level sampled in `requestAnimationFrame`; keep the
screen awake (`@capacitor-community/keep-awake`). Needs: the audio transport and state events
(`voice.state`, partial transcripts).

### Permissions

A matrix of nodes by holders cannot be shown on a phone, and does not have to be: nobody reads a
matrix, they ask one of two questions. The screens answer each.

**"What may X do?" The tree for one holder** (`12-perm-holder.html`). A scrolling row of holders at
the top: Chat, each agent, each remote device, Voice, each extension's own code. Under it one
sentence that sums the column ("Chat may do 9 things without asking, asks for 6, and 3 are off"),
which doubles as the filter: All, Only changed, Timed, Allowed. Then the tree as sections (Built-in
tools, MCP servers, Plugins, Secrets). A tool is a row; its targets are indented rows under it, with
"Add host" as the last. Every row ends in its **Cell**:

- filled green "Allow", amber "Ask", grey "Off": set here
- hollow: inherited or default, with "default" in the second line
- a clock and the remaining time: a timed grant, with its chat and expiry in the second line
- a lock before the cell: always ask

Tapping the cell opens a Sheet with Allow / Ask / Off / Back to default. Allow on a tool that has
targets is not offered; the sheet says "Allow a host instead, or Any host". "Any host" is drawn in
amber with "blank cheque" wherever it appears. Search finds a tool, host or secret across the tree.

**"Who may do Y?" One node across holders** (`13-perm-node.html`). Tapping a row's name. The node's
patterns as chips (Any host, `*.home.example`, `github.com`, Add), and under the selected one every
holder with a three-way **CellSwitch** and where the value came from ("Set by your answer in
'Install Immich'", "Agent · set by you", "Default"). Below: the Always ask switch, the timed grants
on this node with "End now", and Remove pattern.

**Secrets.** A section of the tree and a node page of the same shape: alias, source
(`bitwarden: Portainer API`), type, destinations (exact hosts), last use, and the holders with their
cells. Never a value. A secret without a destination shows an amber note and cannot be set to Allow.

**An agent asks for tools** (`14-perm-request.html`). Opened when an agent is installed or its
`tools:` change, and from the agent's page. The request is shown as a proposed column: each line
with a CellSwitch preset to what the agent asked, which the owner can change before granting. A line
without a target says so. "Grant these" writes the column; "Not now" leaves the agent with nothing
and it shows as "Needs permissions" in Automations. The same page shows an extension's declared
credential at install.

**On a tablet or in the browser** (from `md`): the holder row becomes real columns beside the tree
in the split pane's main area, so the matrix exists where it fits. Same components.

Needs: the tree as a view (`permission.tree`), `permission.set` with node, target, holder, cell,
lock; timed rules with holder `chat:<id>`; the request view for an agent.

### Workspace

**Automations** (`15-automations.html`). Segment Agents | Reminders. An agent row: name, schedule in
words ("Daily 07:00", from cron via a small formatter, raw cron in the detail), how the last run
ended, and a state pill only when something is not normal (Waiting, Running, Needs permissions,
Failed). Recent runs below. Reminders: text, "Thursday 09:00 · in 3 days", and a detail sheet with
Cancel and "Open the chat it came from"; swipe stays as a shortcut.

**Agent** (`16-agent.html`). Description, Run now as the one primary button (it turns into
"Running… · Stop"), schedule with next run, "May do 4 things, asks for 1" leading into its column of
the tree, model and effort, runs with outcome pills. A run opens the transcript read-only with a
back button and no composer; "Continue in a chat" is an explicit action if the daemon supports it.

**Extensions** (`17-extensions.html`). Segment Installed | Library, one search, kind chips. A row:
name, "kind · what it brings · state", and the one action it needs when it needs one (Sign in,
Retry). Add an MCP server by address is a row at the end and a Sheet with labelled fields.

**Extension** (`18-extension.html`). The same page for a catalog entry and an installed one. What
it adds (tools, a skill with "read it"), what it will be allowed in the tree's words and cells,
what the owner must supply. Installed: an On switch for a skill, its tools as links into the tree,
its account, and Remove at the bottom behind a confirmation that keeps today's honest wording. The
skill text renders without its frontmatter; name and description are already the page header.
After Install the page says what is left: "Sign in to Google to finish".

### Settings

**Settings** (`19-settings.html`). A card for the server (name, state, address, version), then
Devices, Workspaces, Accounts; then Notifications, Voice, Appearance (System / Light / Dark), how
long "for a while" lasts; then Disconnect. Demo data is a StatusStrip on every page ("Sample data.
Nothing leaves this phone. Connect a server"), not a row here.

**Devices** (`20-devices.html`). This device first, then the others with kind, what they may do
("approves", "cannot approve") and last seen as a relative time. A device's page has its details and
Forget. A pairing request is a strip here and an Inbox item. Plus starts "Pair another device".

**Workspaces.** A row opens the workspace's page: title (editable in place), folder name with one
line on why it does not change, Make active, Delete. New workspace is a Sheet with two labelled
fields and inline validation.

### States

**Every list** (`21-states.html`): SkeletonRows while loading, EmptyState when empty (what will
appear here and how to make it), ErrorNote with the thing that failed and Try again, and the
StatusStrip when the server is unreachable: "No connection to homelab. Trying again… You can read;
sending waits." Controls that need the server are disabled with that reason, not hidden.

## 5. What this needs from the daemon

The app can build every screen against the demo daemon first. These are the protocol additions,
all in `internal/serve` / `internal/view` and then generated:

| For | Addition |
|---|---|
| Approvals with context | on `approval.request`: `holder`, `tool`, `secret`, `args` or `summary`, `guard`, `locked`, `expiresAt`; recall `timed` with `forSeconds` |
| Inbox | `notification.list` with read state; `approval.history` |
| Permission tree | `permission.tree` view, `permission.set`, the agent request view |
| Media | upload, image refs on `chat.submit` and message views |
| Model and effort | `model.list`, `chat.configure`, both on chat metadata and agents |
| Voice | transport and `voice.state`, partial transcript events |
| Chats | `chat.rename`, `chat.delete` |
| Agents | next run, last outcome, running state, stop |

## 6. Implementation slices

Slice 0 lands first and alone. After it, slices A to J touch disjoint files and can be built in
parallel. Each slice owns its feature folder and its own demo data file; none edits `shared/ui/`,
the theme or `app.routes.ts` (slice 0 registers every route with a placeholder page, so a slice only
replaces its own page component). A slice that needs a protocol message the daemon does not have yet
declares it in its own `*.contract.ts` and serves it from the demo daemon; the generated types
replace it later.

Common acceptance for every slice: `ng build` and `ng test` pass; the screens match their mock in
structure at 390 x 844 in light and dark; every list has loading, empty, error and offline states;
no tappable element under 44 pt; no width media query (`mobile/scripts/no-width-media.mjs`);
screenshots of the new screens in both themes are attached to the change.

### Slice 0. Foundation
Files: `src/theme/**`, `src/styles.scss`, `src/app/shared/ui/**` (new), `src/app/app.routes.ts`,
`src/app/core/demo/` split into `demo-daemon.ts` plus one data file per domain (`data/chat.ts`,
`data/approvals.ts`, `data/permissions.ts`, `data/automations.ts`, `data/extensions.ts`,
`data/settings.ts`, `data/voice.ts`), `shared/markdown.ts` (`breaks: false`).
- Tokens for light and dark, mapped onto Ionic's variables; `:root.dark` class and a
  `ThemeService` (System / Light / Dark, stored in Preferences).
- The components of section 3 with a spec each and one `/dev/ui` page (dev build only) that shows
  them all in both themes.
- All routes of section 2 registered; the wildcard under `/app` goes to `/app/chat`.
- Accepts when: the existing app runs unchanged in dark, is legible in light, and "Manage
  workspaces…" no longer leaves the app.

### Slice A. Shell and navigation
Files: `features/shell/**`, `shared/workspace-header.ts` (deleted), `shared/connection-pill.ts`
(replaced by the strip), `app.ts`.
- Drawer as in `04-drawer.html`: workspace switcher, five destinations with counts, chat search and
  day groups, Settings footer with server state.
- Root pages open the drawer by edge swipe; pushed pages go back by edge swipe.
- StatusStrip for offline and demo on every page.
- Accepts when: every screen is reachable in at most two taps from the drawer; from any pushed page
  back returns to its parent; switching workspace updates chats and counts; at `lg` the drawer is
  pinned and the menu button is gone.

### Slice B. Start and pairing
Files: `features/discover/**`, `features/pair/**`.
- Welcome as `01`, address Sheet, pairing page as `02` with today's four states, the notification
  page after pairing.
- Accepts when: each of the four pairing states has a way forward and a way back; an unreachable
  server gives a sentence, not "Failed to fetch"; the `#c=` link still pairs without typing.

### Slice C. Transcript
Files: `features/chat/**` except the composer; `data/chat.ts`.
- Message layout, thinking line, ToolLine and its Sheet, stopped and denied marks, timed-grant
  strip, copy and retry, header subtitle.
- Accepts when: the demo turn streams, parks with an amber ToolLine and resumes on allow and on
  deny; auto-scroll behaves as today; a 40-line answer has no mid-sentence breaks.

### Slice D. Composer, media, model
Files: `shared/composer/**` (new folder, replaces `shared/composer.ts`), `features/home/**`,
`shared/media/**` (viewer, attachment service), `shared/model/**` (sheet, service),
`data/chat-media.ts`.
- Multi-line composer, attach sheet, tray with upload states, image grid and viewer, model chip
  and sheet, start page as `03`.
- Accepts when: Enter sends on a hardware keyboard and Shift+Enter breaks; six lines then scroll; a
  photo from camera and from the library appears in the tray, uploads (demo), and shows in the
  transcript; the model and effort chosen show in the chip and the header and persist per chat; the
  keyboard still lifts the composer without a jump.

### Slice E. Approvals and Inbox
Files: `features/approvals/**`, `features/inbox/**` (new), `features/joins/**` (folded in),
`core/services/approval.service.ts`, `notification.service.ts`, `push.service.ts`,
`data/approvals.ts`.
- The sheet as `07` with the phrase table, guard note, the remember group, lock, pager, Later.
- Inbox as `08`; deep link from a push as `09`; pairing requests as Inbox items.
- Accepts when: the sheet names holder, tool, target and secret for every demo case (chat, agent,
  voice, with and without secret, with guard note, locked); "Later" frees the app and the count
  stays visible; an allow commits only after the full hold, and letting go early commits nothing; two waiting
  questions are answered one after the other; a push tap on a cold start lands on the right sheet;
  a question answered on another device closes here with a line in Recent.

### Slice F. Voice
Files: `features/voice/**` (new), `data/voice.ts`.
- Full-screen mode with the five orb states, transcript, controls, the approval card (HoldButton
  from slice 0).
- Accepts when: a scripted demo call runs through listening, thinking, speaking and waiting for
  approval; the orb follows a level signal at 60 fps on a mid-range phone and holds still under
  reduced motion; ending returns to the chat with the spoken turns in its transcript.

### Slice G. Permission tree
Files: `features/permissions/**`, `core/services/permission-tree.service.ts` (new),
`data/permissions.ts`.
- By holder as `12`, by node as `13`, secrets, the request page as `14`, the wide layout from `md`.
- Accepts when: with the demo tree of the concept (Homelab, portainer, weather, two secrets) a
  person can answer "what may backup do?" and "who may deploy a stack?" without scrolling sideways;
  default, set, timed and locked cells are told apart without colour alone; Allow cannot be set on
  a tool with targets, only on a pattern; a timed grant shows its chat and expiry and can be ended;
  a changed cell survives a reload of the demo daemon's state.

### Slice H. Automations
Files: `features/agents/**` and `features/reminders/**` moved to `features/automations/**`,
`core/services/agent*.ts`, `reminder.service.ts`, `data/automations.ts`.
- List as `15`, agent page as `16`, run as a read-only transcript, schedule in words, reminder
  detail.
- Accepts when: running an agent is two deliberate taps and shows Running, then the outcome, without
  a toast being the only sign; a run has a back button and no composer; a reminder can be cancelled
  without a swipe.

### Slice I. Extensions
Files: `features/library/**`, `features/skills/**`, `features/plugins/**`, `features/mcp/**` moved to
`features/extensions/**`, their services, `data/extensions.ts`.
- One list and one detail as `17` and `18`, Library as a segment, Add MCP as a Sheet, skill text
  without frontmatter.
- Accepts when: installing from the Library is list, detail, Install, and the page then says what is
  left to do; an MCP server that needs sign-in shows one action and its row does not wrap (the
  layout that breaks today); remove asks once and says what goes with it; the catalog being
  unreachable shows the ErrorNote with Try again.

### Slice J. Settings, devices, workspaces
Files: `features/settings/**`, `features/workspaces/**`, `core/services/accounts.service.ts`,
`data/settings.ts`.
- Settings list as `19`, Devices as `20` with a device page, Workspaces with a workspace page and a
  creation Sheet, Accounts, Notifications, Appearance.
- Accepts when: Appearance switches the theme at once and survives a restart; forgetting this device
  signs out with the existing wording; an invalid workspace name is refused in the field with the
  rule; no workspace switcher appears on household pages.

### Order

0, then A to J in parallel. If hands are few: 0, E (the app's promise), A, C + D, G, then H, I, J, B,
F. Slices E, F, G and D depend on the daemon work of section 5 to leave demo mode; they can be
finished and reviewed against the demo daemon before that.
