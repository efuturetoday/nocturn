---
type: overview
---

# Mail

Mail gives the assistant one mailbox of the workspace: it lists, searches and reads without asking,
and sends only to recipients you allowed.

<div class="n-shots">
  <Shot name="mail" alt="The Mail page: the mailbox's address, IMAP and SMTP servers, the password stored, and Check now, Edit and Remove." />
  <Shot name="draft" alt="A mail draft from the agent mail-morning: To alice@example.com, subject, a formatted body and attachments." />
</div>

<Ask q="What did the plumber write last week?">
<code>mail_search</code> and <code>mail_read</code> run without asking and mark nothing as read.
</Ask>

<Ask q="Send Bob the lemon tart recipe, with the PDF.">
The sheet asks <strong>Send a mail to bob@home.example?</strong> The body goes as text and as HTML, the PDF from the workspace attached.
</Ask>

<Ask q="Save the invoice from that mail.">
<code>mail_attachment_save</code> asks about the path, then writes it into the workspace, <code>mail/</code> by default.
</Ask>

## What it gives you

- **Reading is free.** `mail_list`, `mail_search` and `mail_read` are allowed in chats.
- **Sending asks per recipient.** Each address is checked on its own; one denied recipient stops the
  whole message. Allow an address or a domain to stop asking.
- **Written in Markdown, sent as mail.** The body goes out as plain text and as HTML the daemon
  renders; raw HTML is escaped.
- **Attachments both ways.** Send workspace files or a picture from the chat; list and save what
  arrives.
- **Drafts you can edit.** An agent's mail waits as a draft with a rich-text body and attachment rows
  you can change.
- **The password stays home.** It is kept in the workspace's vault and accepted only over a private
  connection.

## How it works

```mermaid
sequenceDiagram
    participant M as Model
    participant T as Tree
    participant P as Phone
    participant S as SMTP
    M->>T: mail_send to bob, carol
    T->>P: Send a mail to bob?
    P-->>T: allow
    Note over T: carol: allowed
    T->>S: one message, both
```

## Set up the mailbox

You need a mailbox with IMAP over TLS and SMTP submission, and `NOCTURN_MASTER_PASSPHRASE` set.

1. In **Extensions**, under **Built in**, tap **Mail**, then **Set up the mailbox**.
2. Fill in **Address** and **Password**. Leave **IMAP server** and **SMTP server** empty to have them
   found from the address, or give them as `host:port`. **Sends as** only if mail should go out from
   another address.
3. Tap **Set up the mailbox**. nocturn logs in to both servers before it keeps anything.
4. Tap **Check now**. It says **It works.** and what it saw.

From the terminal instead:

```sh
printf %s "$PASSWORD" | nocturn mail setup --user alice@home.example
nocturn mail check
nocturn reload
```

A separate app password for sending: `printf %s "$SMTP_PASSWORD" | nocturn secret set mail/smtp`.

## Allow recipients

```sh
nocturn perms set chat mail_send 'bob@home.example' allow --reload
nocturn perms set chat mail_send '*@home.example' allow --reload
```

Or choose **Always** on the approval. Agents, voice and paired devices get no mail tools until you
allow them; voice never sends mail.

## Attachments

| Direction | How | Limit |
|---|---|---|
| sending | `mail_send` takes workspace paths or a picture from the conversation | 10 files, 10 MB together |
| receiving | `mail_read` lists a message's attachments; `mail_attachment_save` saves one | asks about the path; never overwrites |

In a draft, each attachment is a row with a remove key, and **Add a file** offers **Take a photo**,
**Choose a photo** and **Choose a PDF**.

## The draft editor

A draft's body is rich text with **B**, **I**, **List**, **1.**, **Link** and **Quote**, and
**Preview** to see it as it will go out. What you change is exactly what is sent when you hold **Hold
to send** ([Review a draft](../control/approvals/review-a-draft.md)).

## Change or remove it

On the Mail page, **Edit** changes the settings; **Remove** deletes the mailbox and its passwords. The
mail tools follow at once.

## Related

- [Permission reference: address patterns](../control/permissions/reference.md#target-types)
- [CLI: nocturn mail](../run/cli.md#nocturn-mail)
- [Work items](work-items.md)
