---
type: overview
---

# Work items

Work holds what should outlive a chat: notes, tasks with reminders, questions for you, recipes, and
drafts an agent left for you, in collections every device shares.

<div class="n-shots">
  <Shot name="work" alt="Work: what waits on you, the collections with their open counts, and the items." />
  <Shot name="work-item" alt="A recipe item, Shakshuka with feta, in the collection Recipes." />
</div>

<Ask q="Remind me to call the dentist tomorrow at nine.">
A task with a reminder. At nine it pops in the Inbox (and as a push, where push is set up), with snooze on its page.
</Ask>

<Ask q="Put shakshuka with feta into my recipes.">
A recipe card in the collection <strong>Recipes</strong>; ask about it later on its own page.
</Ask>

<Ask q="Change the oven temperature in the shakshuka to 200 degrees.">
The item changes, and the version before is kept: <strong>History › Versions</strong> can put it back.
</Ask>

## What it gives you

- **Kinds that fit.** A note, a task (with a reminder and a place), a question that waits on you, a
  recipe card, and a draft.
- **Collections.** Group items, shown as cards or as a list; **All open** shows what is waiting, open,
  upcoming and done.
- **A chat per item.** Each item has its own short conversation, with the item as its context.
- **Versions.** Every change keeps the version before, up to 50 per item, and restoring one keeps the
  current one too.
- **Pictures and PDFs.** Attach photos and documents to an item.
- **Drafts.** A call an agent parked for you is a draft item, to send, change or reject.

## How it works

```mermaid
sequenceDiagram
    participant M as Model
    participant W as Work
    participant P as Phone
    M->>W: work_create task, remind_at 09:00
    Note over W: kept in work.json
    W-->>P: in Work, on every device
    Note over W: 09:00
    W->>P: Inbox and notification
    P->>W: done, or snooze
```

Creating and changing items is allowed for chats and agents; restoring a version asks.

## Make items

- **Ask in a chat:** "Note that the boiler was serviced today."
- **By hand:** in **Work**, tap **New item**: **Title**, **Type**, **Note**, **When (optional)**,
  **Place (optional)**, then **Make item**. **New collection** asks for a **Name** and what it
  **Holds**.

On an item's page, the **…** menu marks it done, drops it, snoozes a reminder that popped, moves it
to another collection, attaches a picture or a PDF, or opens its full chat.

## Ask about an item

Type into **Ask about this** at the bottom of an item. The answer can change the item; the last four
messages stay on the page, the rest under **Open full chat**. A PDF on an item reaches the model by
its name only, not its content.

## Go back to a version

Under **History**, tap **Versions**, choose one, and tap **Restore this version**. What the item says
now is kept as a version of its own.

## Drafts

An agent on a schedule does not wait for an approval: it parks the call as a draft, with everything
it would do. A mail draft shows its recipients, subject, body and attachments as you would send them.
How to send, change or reject one: [Review a draft](../control/approvals/review-a-draft.md).

## Limits

| What | Limit |
|---|---|
| Versions per item | 50 |
| A PDF on an item | 16 MiB (`NOCTURN_FILE_MAX_BYTES`) |
| Pictures per pick | 4 |
| A draft waits | 7 days (`parkFor` in `workspace.json`) |

Items live in the workspace's `work.json`, their versions in `work-revisions/`.

## Related

- [Mail](mail.md)
- [Automations](automations.md): watches can create and update items
- [Built-in tools: work](../control/permissions/tools.md#work-reminders-and-time)
