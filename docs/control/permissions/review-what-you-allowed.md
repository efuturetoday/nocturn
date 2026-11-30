---
type: how-to
---

# Review what you allowed

This guide finds every allow in a workspace, tells you where each came from, and ends the ones you
no longer want.

## Filter a column

1. Open **Permissions**. On a phone, pick the column: **Chat**, **Voice**, or **Others** for an agent,
   a device, a widget, a watch or an extension.
2. Under **Show**, choose a filter:

| Filter | Shows |
|---|---|
| **All** | every place the holder can reach |
| **Changed** | what differs from the default: your edits and kept answers |
| **Timed** | allows that end at a set time, from answers such as **2 h · this chat** |
| **Allowed** | every place where the holder runs without asking |

The line above the filter sums the column, for example **18 allow, 12 ask, 2 off for Chat**.

<Shot name="permissions" alt="The Chat column with its counts, the Show filter, and rows such as github.com allowed for one more hour in one chat." />

## Read a cell

Each row ends in its cell. A filled square was set; a hollow one is the default; a time beside it
(`1h`) is how long a timed allow has left; a lock means **Always ask**. Tap the cell, and **Now**
says where it came from:

| Origin | Meaning |
|---|---|
| Set by you | your edit in the app or with `nocturn perms` |
| Set by your answer in "`<chat>`" | an **Always** answered in that chat |
| Timed until `HH:MM` | a **for a while** answer, until then |
| Installed with `<extension>` | what installing an extension granted |
| Inherited from `<place>` | an off or ask from above |
| Default | the code's default, nobody changed it |

## Compare holders on a desktop

On a wide screen, Permissions is one table: a row per place, a column for **Chat** and **Voice**,
and one folded column per group of holders. Tap a group's head to unfold it, or pin up to three
holders with **Compare**.

<Shot name="permissions-matrix" wide alt="The permission table on a desktop, with columns for Chat, Voice, Agents, Widgets and watches, Devices and Extensions." />

## See the answers you gave

Open the **Inbox** and tap **Recent**. Every approval is listed with how it ended: **Allowed once**,
**Allowed for a while**, **Allowed always** or **Denied**, and who asked.

<Shot name="inbox-recent" alt="The Recent tab of the Inbox, listing answered approvals and finished runs." />

## End what you no longer want

- **A timed allow.** Tap the strip **Allowed in this chat** in the chat and choose **End now**, or
  tap **End now** under **Timed** on the tool's page.
- **Anything else.** Tap the cell and choose **Back to default**, or set it to **ask** or **off**.

## From the terminal

```sh
nocturn perms show                       # the chat column: what is not off
nocturn perms show --holder agent:digest # one agent's column
nocturn perms show --node http_read      # one tool across every holder
nocturn perms show --all                 # include what is off by default
```

Each line names the place, its cell and where it came from: `set by owner`,
`set by answer in chat <id>`, `timed until 15:04`, `inherited from <place>` or `default`.

## Related

- [Permission reference](reference.md)
- [Make a tool always ask](make-a-tool-always-ask.md)
