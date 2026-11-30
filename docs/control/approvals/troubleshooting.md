---
type: troubleshooting
---

# Troubleshooting approvals

## The chat stopped, but no sheet came up

The question waits aside: the app was in the background, or you tapped **Later** before. Open the
**Inbox** and tap **Review** on the row with `appr` in its left column. In the chat, a **Wait** line
with **Review** opens it too.

## The call was refused, and I never answered

An approval in the app is denied after two minutes without an answer. **Inbox › Recent** then says
**No answer in time**. Ask again in the chat; the model gets a fresh question.

When no phone or browser is connected at all, nobody can answer, and the call is denied unless push
wakes a phone ([Approval reference](reference.md#push-notifications)).

## No push notification arrives

Push needs an app built with your own Apple or Firebase account, and the daemon configured with its
keys ([Configuration](../../run/configuration.md)). The published TestFlight and APK builds are tied
to this project's accounts, so a daemon with keys of your own cannot wake them. Keep the app open, or
answer from the Inbox when you are back.

## Only Once is offered

That is by design for every holder except a chat: an agent, a paired device, voice, a widget and a
watch ask every time. To let one of them go on without asking, set its cell to allow in
[Permissions](../permissions/allow-a-tool-for-an-agent.md).

## Always is hatched

The place is set to **Always ask**, so no answer can keep an allow there. Turn the lock off on the
tool's page in **Permissions**, or leave it: that is what the lock is for.

## A draft disappeared

A draft waits seven days, then it is dropped and the agent is told the call did not run. Change the
time with `parkFor` ([Review a draft](review-a-draft.md#drafts-run-out)).

## A changed SSH host key is refused

The host presents another key than the one you trusted. nocturn refuses it, because it may be
someone in between. Remove the old key under **Extensions › SSH**; the next command asks about the
new one ([Host keys](../ssh/host-keys.md)).
