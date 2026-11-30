---
type: tutorial
---

# Answer an approval

In this quickstart you open a waiting approval, read what it would do, and allow it once. It runs in
the app's demo mode, so you need no server: only the app on a phone.

## 1. Open the demo

Open the app and tap **Look around with sample data**, or
[open the demo in your browser](https://efuturetoday.github.io/nocturn/demo/). You land on Home with
a **DEMO** strip at the top: nothing you do here leaves the device.

## 2. Find what waits

Swipe from the left edge and tap **Inbox**. Under **Waiting**, the section **Needs an answer** lists
drafts, a question and approvals. An approval has `appr` in its left column.

<Shot name="inbox" alt="The Inbox in demo mode, with drafts, a question and two approvals waiting." />

## 3. Open the approval

Tap **Review** on **Add a DNS entry on fw.home.example**. The sheet slides up with the question as
its headline and who asks beneath it: **Chat · Install Immich**.

<Shot name="approval" alt="The approval sheet: Add a DNS entry on fw.home.example?, with Tool, Target, Secret and Request, Remember set to Once, and Deny beside Hold to allow." />

## 4. Read what it would do

| Line | What it tells you |
|---|---|
| **Tool** | the tool the model wants to call |
| **Target** | what the call is checked against: here a host |
| **Secret** | the credential the call carries, and the one host it is sent to |
| **Request** | the call's arguments; tap **All** for the whole of them |

## 5. Allow it once

Leave **Remember** on **Once**. Hold **Hold to allow** until the bar fills, about a second and a
half. The sheet moves on to the next waiting question; tap **Later** to close it.

## 6. See what you decided

Tap **Recent** in the Inbox. The answer is the first row: `once` in the left column and **Allowed
once · Chat · Install Immich** beneath it. Because it was once, the same call asks again next time.

## Next steps

<CardGrid :cols="3">
  <Card title="Choose how long a yes counts" href="/control/approvals/how-long-a-yes-counts">
    Two hours in one chat, or always, and how to take it back.
  </Card>
  <Card title="Your first approval" href="/control/permissions/first-approval">
    Do the same against your own daemon, and find the rule it leaves.
  </Card>
  <Card title="Review a draft" href="/control/approvals/review-a-draft">
    Open the demo's mail drafts and send one back with a change.
  </Card>
</CardGrid>
