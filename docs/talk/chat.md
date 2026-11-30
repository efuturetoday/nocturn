---
type: overview
---

# Chat

A chat is a conversation with the assistant in one workspace, the same on your phone, in a browser and
in the terminal.

<div class="n-shots">
  <Shot name="chat" alt="A chat in the app: a bar chart of monthly rain with v2 of 2, the assistant's answer, and a table of flights." />
  <Shot name="chat-model" alt="The sheet Model for this chat: Quick, Standard, Deep and Omni, Effort Low, Medium, High, and Use this model." />
</div>

<Ask q="Show me the rain in Porto per month as bars.">
A chart appears in the chat. <strong>More › Ask to change…</strong> puts "Change …:" into the composer; the new version replaces the old one, and ‹ › go back.
</Ask>

<Ask q="Which flights to Lisbon in October are under 150 euros?">
A table you can sort, copy as CSV or open full screen. Reaching the airline's site asks first.
</Ask>

<Ask q="Check the build again in ten minutes.">
The assistant sets itself a wake with <code>wake</code> and comes back to this chat on its own, even after a restart.
</Ask>

## What it gives you

- **Kept on the server.** A chat is a file in the workspace's `chats/` folder; the app, the browser
  and the terminal see the same chats. A turn keeps running when the phone locks.
- **Every step in view.** Each tool call shows as a line you can open for its arguments and result.
- **Charts, tables, diagrams and pages.** `show_chart` (Vega-Lite), `show_table`, `show_diagram`
  (Mermaid) and `show_html` draw in the chat; a page runs its scripts only after you tap **Run**.
- **Pictures and voice notes.** Up to four pictures a message (JPEG, PNG, WebP), and voice notes when
  the model or a transcriber can hear them.
- **A model per chat.** Tap the line under the title to choose the preset and the effort.
- **Memory and knowledge.** The assistant keeps notes about you and searches your documents.

## How it works

```mermaid
sequenceDiagram
    participant P as Phone
    participant D as Daemon
    participant M as Model
    P->>D: a message
    D->>M: the chat so far
    M-->>D: tokens, tool calls
    D-->>P: streamed as they come
    Note over P: the phone locks
    D->>M: the turn goes on
    Note over P: open the chat again
    D-->>P: the turn so far, then live
```

The daemon owns the turn: a phone that disconnects, switches chats or reconnects sees the same
conversation. A turn has two minutes of its own time; waiting for an approval does not count.

## Start a chat

On Home, type into **Ask nocturn**, or tap **New chat** in the drawer. In a chat:

| Do this | How |
|---|---|
| Attach pictures | the `+` key: **Camera**, **Photos** or **Files** |
| Record a voice note | hold the microphone in an empty composer; slide to cancel, up to lock |
| Change the model | tap the line under the title: **Model for this chat**, **Effort**, **Use this model** |
| Copy or retry an answer | long-press it: **Copy**, **Retry** |
| Talk instead | the waveform key, **Talk live** ([Voice](voice.md)) |

## Models

The presets come from `nocturn-data/models.json`; without it there is one, `OPENAI_MODEL`. A preset
says whether its model takes pictures, hears audio and takes an effort:

```json [nocturn-data/models.json]
{
  "default": "standard",
  "presets": [
    { "name": "quick", "label": "Quick", "model": "gpt-5-mini" },
    { "name": "standard", "label": "Standard", "model": "gpt-5", "images": true, "effort": true },
    { "name": "omni", "label": "Omni", "model": "vendor/omni-model", "audio": true }
  ]
}
```

A chat on a preset without pictures cannot send them; the sheet says so and offers **Choose model**.
All fields: [Configuration](../run/configuration.md#data-folder).

## Blocks

| Block | Tool | You can |
|---|---|---|
| Chart | `show_chart` | tap a mark to read its values; download PNG or SVG |
| Table | `show_table`, up to 500 rows | download or copy as CSV |
| Diagram | `show_diagram` | download SVG |
| Page | `show_html` | **Run** its scripts; it has no network; download HTML |

Each has **Source**, **More** and **Full**. **More › Ask to change…** asks for a new version; the
newest shows "v2 of 2" with ‹ › to the earlier ones. A block is at most 256 KiB
(`NOCTURN_SHOW_MAX_BYTES`). The terminal names a block in one line instead of drawing it.

## Memory

The assistant keeps short notes about you in the workspace's `memory/` folder, one Markdown file
each, with a `description` line. Writing a note is allowed in a chat you watch and asks for an agent;
voice cannot. The list of notes goes into every conversation, up to about fifty.

## Knowledge

Put documents into the workspace's `mnt/knowledge/` folder and the assistant can search them with
`knowledge_search`. Markdown and text files are indexed (not PDFs), every minute, through an embedding
endpoint: `NOCTURN_EMBED_*`, or the `OPENAI_*` endpoint when those are not set.

```sh
nocturn knowledge index     # now, instead of within a minute
nocturn knowledge status
```

## The persona

`PERSONA.md` in the workspace's folder replaces the built-in instructions for chats (not agents). It
takes effect at the next message. An example is in `examples/workspace/PERSONA.md`.

## In a browser and the terminal

The daemon serves the same app to a browser at its address (`--no-web` turns that off); a browser
pairs like a phone. `nocturn` with no command opens a full-screen terminal chat
([CLI](../run/cli.md#nocturn)).

## Explore talking

<CardGrid :cols="3">
  <Card title="Voice" href="/talk/voice">
    Talk live from the app, or from a speaker in the room.
  </Card>
  <Card title="Approvals" href="/control/approvals/">
    What happens when a chat wants to reach out.
  </Card>
  <Card title="Configuration" href="/run/configuration">
    Limits for pictures, voice notes and blocks.
  </Card>
</CardGrid>

## Related

- [How a request runs](../start/fundamentals/how-a-request-runs.md)
- [Built-in tools](../control/permissions/tools.md)
