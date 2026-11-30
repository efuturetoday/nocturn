---
type: reference
---

# Approval reference

What an approval shows, the answers it takes, what each answer keeps, and its time limits.

## The sheet

| Part | What it shows |
|---|---|
| Question | the action in plain words, from the tool and its target: **Read from example.com?**, **Send a mail to bob@home.example?**, **Run a command on fw.home.example as admin?** A tool without words of its own reads **Use `<tool>` on `<target>`?** |
| Who asks | **Chat · `<chat>`**, **Agent `<name>`**, **Remote `<device>`**, **Voice** or **Own code `<extension>`**, and "1 of 3" when several wait |
| **Tool** | the tool's name |
| **Target** | what the call is checked against: a host, a path, an address, or a host and command |
| **Host**, **User**, **Command**, **Key** | an SSH command, in place of Target |
| **Secret** | the credential the call carries, with the one host it is sent to |
| **Cost** | an image model's price per picture, when one is set |
| **Request** | the call's arguments in one line; **All** shows the whole |
| **Remember** | how long the answer counts (below) |
| **Deny**, **Hold to allow** | deny is a tap; allow is a hold of 1.5 seconds |
| **Later** | closes the sheet; the question keeps waiting in the Inbox |

The sheet cannot be swiped away. It closes when no question waits, or when you tap **Later**.

## Remember

| Key | Offered when | Stores |
|---|---|---|
| **Once** | always | nothing |
| **`<duration>` · this chat** | a chat asks | a timed allow in that chat's own column; `2 h` unless `forAWhile` says otherwise |
| **Always** | a chat asks | an allow in the `chat` column, on the target |
| **Always**, **Wider** | the target type has a wider pattern | an allow on that pattern: `*.example.com`, `notes/*`, `*@example.com` |

Keys that would remember are drawn hatched on a locked place, with the reason. An agent, a device,
voice, a widget or a watch is offered **Once** only.

## Outcomes in the Inbox

**Recent** lists how each approval ended. The left column is a short kind:

| Column | Line beneath | Meaning |
|---|---|---|
| `once` | Allowed once | allowed this call |
| `for` | Allowed for a while | allowed, timed |
| `alw` | Allowed always, or Allowed always for `<pattern>` | allowed, kept |
| `deny` | Denied | refused |
| `gone` | No answer in time | nobody answered within two minutes |
| `gone` | No longer needed | the turn was cancelled before an answer |

" on another device" is added when another phone or browser answered.

## Time limits

| What | Limit | Setting |
|---|---|---|
| An approval in the app | denied after 2 minutes | none |
| An approval in the terminal chat | waits until answered | none |
| "For a while" | 2 hours | `forAWhile` in `workspace.json` |
| A draft | dropped after 7 days | `parkFor` in `workspace.json` |
| A pairing code | 5 minutes, 5 attempts | none |

## Who can answer

| Device | Answers approvals |
|---|---|
| the app on a phone, a browser | yes |
| a voice satellite | never; it speaks in its room only |
| an MCP client | never; its own calls ask you |
| the terminal chat (`nocturn`) | its own chats' approvals, in the terminal |

## Push notifications

When no device is connected, the daemon can wake a phone with a push. It needs an app built with
your own Apple or Firebase account and the `NOCTURN_APNS_*` or `NOCTURN_FCM_CREDENTIALS` variables
([Configuration](../../run/configuration.md)). The push only wakes the phone and carries no authority:
you answer in the app. **Settings › Notifications** shows which kinds this device receives.

## Related

- [Approvals](index.md)
- [Permission reference](../permissions/reference.md)
