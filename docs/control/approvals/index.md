---
type: overview
---

# Approvals

An approval is the question nocturn asks your phone before a call reaches out or changes something.

<div class="n-shots">
  <Shot name="approval" alt="An approval sheet over a chat: Add a DNS entry on fw.home.example?, with the tool, the target, the secret it uses, the request, Remember set to Once, and Deny beside Hold to allow." />
  <Shot name="inbox" alt="The Inbox: drafts, a question and approvals waiting, each with a Review key." />
</div>

<Ask q="What is the title of the page at https://example.com?">
The turn stops and a sheet asks <strong>Read from example.com?</strong> You hold <strong>Hold to allow</strong>, and the answer follows.
</Ask>

<Ask q="Send Bob the shopping list.">
The sheet asks <strong>Send a mail to bob@home.example?</strong> Each recipient is asked on its own, and one denied recipient stops the whole message.
</Ask>

<Ask q="Save that summary as notes/today.md.">
The sheet asks <strong>Write to notes/today.md?</strong> Choose <strong>Always</strong> and <strong>Wider</strong>, and writes into <code>notes/</code> stop asking in every chat.
</Ask>

## Why it works this way

- **Written from the action.** The question comes from the tool and its target, never from the
  model's words, so injected text cannot dress up a request.
- **Held, not tapped.** Deny is a tap; allowing means holding the key for a second and a half, so a
  stray touch cannot.
- **Remembered only when you say so.** The default is **Once**. A no is never remembered.
- **On every device at once.** Every connected phone and browser gets the question. The first
  answer closes it everywhere.
- **Waits in the Inbox.** Tap **Later** and the question stays under **Waiting**, with a **Review**
  key, until you answer it or it runs out.
- **Never from a speaker.** A spoken session or a satellite cannot approve; its questions come to your
  phone.

## How it works

```mermaid
sequenceDiagram
    participant M as Model
    participant T as Permission tree
    participant P as Your phone
    M->>T: http_read example.com
    Note over T: chat column: ask
    T->>P: Read from example.com?
    alt hold to allow
        P-->>T: allow, remember once
        T-->>M: the page
    else deny, or 2 minutes pass
        P-->>T: deny
        T-->>M: refused
    end
```

An agent on a schedule does not wait for you: its call is parked as a **draft** in the Inbox, with
everything it would do, and you send, change or reject it later.

## Explore approvals

<CardGrid :cols="3">
  <Card title="Answer an approval" href="/control/approvals/answer-an-approval">
    Try the sheet in demo mode: read it, choose how long, hold to allow.
  </Card>
  <Card title="Choose how long a yes counts" href="/control/approvals/how-long-a-yes-counts">
    Once, two hours in one chat, or always, and how to end it early.
  </Card>
  <Card title="Review a draft" href="/control/approvals/review-a-draft">
    Change, send, reject or send back what an agent left for you.
  </Card>
  <Card title="Approval reference" href="/control/approvals/reference">
    Every field, answer, outcome and time limit in one place.
  </Card>
  <Card title="Troubleshooting" href="/control/approvals/troubleshooting">
    No sheet, no push, an answer you cannot choose.
  </Card>
</CardGrid>

## Related

- [How a request runs](../../start/fundamentals/how-a-request-runs.md)
- [Permissions](../permissions/index.md)
- [The permission tree](../../start/fundamentals/permission-tree.md)
