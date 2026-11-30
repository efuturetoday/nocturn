# How to add your mailbox

This guide lets the assistant list, search and read your mail, and send a message when you approve
each recipient. It assumes the mailbox offers IMAP over TLS and SMTP submission, and that nocturn
runs with `NOCTURN_MASTER_PASSPHRASE` set.

## Steps

1. In the app, open **Extensions**, tap **Mail** under **Built in**, then **Set up the mailbox**.
2. Fill in **Address** and **Password**. Leave **IMAP server** and **SMTP server** empty to have them
   found from the address, or give them as `host:port`. Fill in **Sends as** only if mail should go
   out from another address.
3. Tap **Set up the mailbox**. nocturn logs in to both servers before it keeps anything; if either
   fails, it shows the error and keeps nothing. Once it is kept, the workspace reloads and has the
   mail tools.
4. On the Mail page, tap **Check now**. You should see **It works.**

The password needs a private connection (the machine nocturn runs on, TLS, or the home network).
From the terminal instead, on the machine nocturn runs on:

```sh
printf %s "$PASSWORD" | nocturn mail setup --user alice@home.example \
  --imap mail.home.example:993 --smtp mail.home.example:587   # both optional
nocturn mail check
nocturn reload      # a running daemon then has the mail tools
```

If your provider wants a separate app password for sending, set it after the setup with
`printf %s "$SMTP_PASSWORD" | nocturn secret set mail/smtp`. It is used from the next connection on.

## What asks

- [`mail_list`](../reference/tools.md#mail_list), [`mail_search`](../reference/tools.md#mail_search)
  and [`mail_read`](../reference/tools.md#mail_read) run in a chat without asking, and mark nothing
  as read.
- [`mail_send`](../reference/tools.md#mail_send) asks about each recipient until you allow that
  address. One denied recipient stops the whole message.

To let a chat send to an address or a domain without asking:

```sh
nocturn perms set chat mail_send 'bob@home.example' allow --reload
nocturn perms set chat mail_send '*@home.example' allow --reload
```

Agents, voice and paired devices get no mail tools until you allow them
([The permission tree](../tour.md#the-permission-tree)).

## Attachments

`mail_read` lists a message's attachments, and `mail_attachment_save` saves one into the workspace
(it asks about the path). `mail_send` attaches workspace files or a picture from the conversation.

## Result

Ask "What did the plumber write last week?" and the assistant searches and reads your mail. To
change or remove the mailbox, tap **Edit** or **Remove** on the Mail page; the tools follow at once.

See also: [`nocturn mail`](../reference/cli.md#mail) · [How to give a server its token](give-a-server-its-token.md)
