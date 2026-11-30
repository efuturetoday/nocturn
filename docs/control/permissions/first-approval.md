---
type: tutorial
---

# Your first approval

In this quickstart you allow a host for every chat, find the rule your answer left in
**Permissions**, and take it back. You need a running daemon and a paired phone
([Getting started](../../start/getting-started.md)).

## 1. Ask for something that reaches out

In a new chat, send:

```text
What is the title of the page at https://example.com?
```

The sheet asks **Read from example.com?**, with the tool `http_read` and the target `example.com`.

## 2. Allow it always

Under **Remember**, choose **Always**. Leave **This target** chosen beneath it, then hold **Hold to
allow** until the bar fills. The answer follows in the chat.

## 3. Ask again

In another chat, ask for the same page. This time no sheet comes up: the allow holds for every chat.

## 4. Find the rule

Swipe from the left edge and tap **Permissions**. On the **Chat** tab, `http_read` now has a row
`example.com` with **allow** at its end. Tap the cell: **Now** says **Set by your answer in** and
the chat's name.

<Shot name="permission-node" alt="The page of http_read in Permissions, with its hosts and who may read from them." />

From the terminal, on the daemon's machine, the same rule reads:

```sh
nocturn perms show --node http_read
```

## 5. Take it back

In the cell's sheet, tap **Back to default**. The row is gone, and the next request to `example.com`
asks again. From the terminal instead:

```sh
nocturn perms clear chat http_read example.com --reload
```

## Next steps

<CardGrid :cols="3">
  <Card title="Allow a tool for an agent" href="/control/permissions/allow-a-tool-for-an-agent">
    Agents start with nothing; give one exactly what it needs.
  </Card>
  <Card title="Make a tool always ask" href="/control/permissions/make-a-tool-always-ask">
    Keep a tool asking, whatever anyone answers.
  </Card>
  <Card title="Review what you allowed" href="/control/permissions/review-what-you-allowed">
    See every allow, timed or kept, and end the ones you no longer want.
  </Card>
</CardGrid>
