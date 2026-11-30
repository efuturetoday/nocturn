---
type: overview
---

# Skills

A skill is written instructions the assistant follows for one kind of task: a `SKILL.md` in a folder,
with no code and no new permissions.

<div class="n-shots">
  <Shot name="extensions" alt="Extensions › Installed: MCP servers, plugins and skills with their state, and SSH, Mail and Vaultwarden under Built in." />
</div>

<Ask q="Proofread this paragraph. (with the proofread skill)">
The assistant loads the skill, returns the corrected text first, then a short list of what it changed.
</Ask>

<Ask q="Give me my brief for today. (with the daily-brief skill)">
The skill says what goes into the brief; every tool it uses on the way still meets your permission tree.
</Ask>

<Ask q="Write the release notes for this diff. (with a skill of your own)">
Your instructions shape the answer; nothing new may run because of them.
</Ask>

## What it gives you

- **Grants nothing.** A skill's body is context, never authority: it can only shape how the
  assistant uses the tools it already has.
- **Loaded when needed.** The model sees each skill's name and description and loads the body with
  `skill_load` when a task fits.
- **Files beside it.** A skill may bring references, templates or scripts; `skill_read` reads them,
  and `code_run` can run a script in the sandbox.
- **Switch it off without deleting it.** **Use this skill** on its page; off keeps the folder.

## How it works

```mermaid
sequenceDiagram
    participant M as Model
    participant N as nocturn
    Note over M: sees name and description
    M->>N: skill_load proofread
    N-->>M: the SKILL.md body
    M->>N: skill_read template.md
    N-->>M: the file
```

## Write a skill

Create a folder in the workspace's `extensions/` with a `SKILL.md`:

```md [nocturn-data/workspaces/main/extensions/release-notes/SKILL.md]
---
name: release-notes
description: Turn a diff or a list of commits into notes a human would read. Use when asked for release notes or a changelog.
---
# Release notes

1. Group the changes by what a user notices: new, changed, fixed.
2. One line each, in plain words; no commit hashes.
3. End with anything a user must do after updating.
```

Then make the running daemon read it:

```sh
nocturn reload
```

It appears on the `skills:` line of the output, and under **Extensions › Installed**.

## The frontmatter

| Field | Rule |
|---|---|
| `name` | lowercase letters, digits and `-`, 1 to 64 characters; the folder's name if empty; may not contain `anthropic` or `claude` |
| `description` | required, at most 1024 characters: what it does and when to use it, since that is what the model chooses by |

The body may be up to 256 KiB. A skill can use the extension's settings as <code v-pre>{{config.&lt;name&gt;}}</code>; until
they are set, the model sees a notice to run `nocturn config <folder>` instead of the body.

## Turn it off or remove it

On its page in **Extensions**, turn off **Use this skill** to keep the folder and hide the skill from
the assistant. **Remove from main** deletes the folder: there is no trash for skills. A skill that
comes inside a plugin or an MCP server folder goes with that extension.

## Related

- [Library](library.md)
- [Plugins](plugins.md): when the assistant needs a tool it does not have
- [Built-in tools: skill_load](../control/permissions/tools.md#skill_load)
