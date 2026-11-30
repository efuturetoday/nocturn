---
layout: home
title: nocturn
titleTemplate: Your secure personal AI assistant

hero:
  name: nocturn
  text: Your secure personal AI assistant.
  tagline: One small binary on your own machine. It works with your tools, and asks your phone before it reaches out or changes anything.
  image:
    src: /icon.svg
    alt: The nocturn icon
  actions:
    - theme: brand
      text: Get started
      link: /start/getting-started
    - theme: brand
      text: Try the demo
      link: https://efuturetoday.github.io/nocturn/demo/
    - theme: alt
      text: How it stays safe
      link: /start/fundamentals/
    - theme: alt
      text: GitHub
      link: https://github.com/efuturetoday/nocturn
---

<div class="n-facts">
  <div><span class="n-fact-label">Single binary</span><span>one static file; nothing to install beside it</span></div>
  <div><span class="n-fact-label">≈11 MB</span><span>the download, with the web app inside</span></div>
  <div><span class="n-fact-label">No runtime</span><span>no Node, no Python, no database, no cloud service of its own</span></div>
  <div><span class="n-fact-label">Sandboxed</span><span>plugins and scripts run in a WebAssembly sandbox; their one way out is the gated tools</span></div>
  <div><span class="n-fact-label">Stays home</span><span>everything it keeps is one folder on your machine</span></div>
  <div><span class="n-fact-label">Runs on</span><span>Linux, macOS and Windows, amd64 and arm64</span></div>
</div>

## Quickstart

<div class="n-quickstarts">
<div class="n-quickstart">

### Run the daemon

Put your model endpoint into `.env`, then start it.

::: code-group

```sh [Docker]
docker run -d --name nocturn \
  -p 8080:8080 \
  -v nocturn-data:/data/nocturn-data \
  --env-file .env \
  ghcr.io/efuturetoday/nocturn:latest
```

```sh [Binary]
tar -xzf nocturn_0.4.0_linux_amd64.tar.gz
./nocturn serve
```

:::

The image is published from the next release on. [Docker](/run/docker)

</div>
<div class="n-quickstart">

### Pair your phone

Install the app ([iPhone](https://testflight.apple.com/join/TdMWnxYF), [Android](https://efuturetoday.github.io/nocturn/android/)), tap **Connect** and type the code.

::: code-group

```sh [Docker]
docker exec nocturn nocturn pair
# pairing code: 482913
```

```sh [Binary]
./nocturn pair
# pairing code: 482913
```

:::

</div>
<div class="n-quickstart">

### Try the demo

[Open the demo in your browser](https://efuturetoday.github.io/nocturn/demo/): the app with sample data, and nothing leaves the browser. Approve a request, open the mail draft, look at the permission tree.

On a phone, the app's **Look around with sample data** opens the same demo.

</div>
</div>

<CardGrid title="Talk to it" :cols="2">
  <Card title="Chat" href="/talk/chat">
    Chats with charts, tables, pictures and voice notes, the same on every device.
  </Card>
  <Card title="Voice" href="/talk/voice">
    Talk to it live from the app, or from a speaker in the room.
  </Card>
</CardGrid>

<CardGrid title="Let it know you" :cols="4">
  <Card title="Persona" href="/know/persona">
    Your own instructions for every chat, one file per workspace.
  </Card>
  <Card title="Memory" href="/know/memory">
    Short notes it keeps about you, as plain files you can edit.
  </Card>
  <Card title="Knowledge" href="/know/knowledge">
    Your documents, searched by meaning before it answers.
  </Card>
  <Card title="Files" href="/know/files">
    The folder it may read and write, and what it mails out.
  </Card>
</CardGrid>

<CardGrid title="Let it work" :cols="4">
  <Card title="Work items" href="/work/work-items">
    Notes, tasks and questions that outlive a chat, and actions waiting for you.
  </Card>
  <Card title="Mail" href="/work/mail">
    Search and read your mailbox; every new recipient asks first.
  </Card>
  <Card title="Automations" href="/work/automations">
    Agents on a schedule, and watches that tell you when something changes.
  </Card>
  <Card title="Widgets" href="/work/widgets">
    Live numbers, lists and charts on Home, refreshed without a model.
  </Card>
</CardGrid>

<CardGrid title="Stay in control" :cols="4">
  <Card title="Approvals" href="/control/approvals/">
    A question written from the action, answered by holding a button.
  </Card>
  <Card title="Permissions" href="/control/permissions/">
    One table decides what every chat, agent and device may do.
  </Card>
  <Card title="Secrets" href="/control/secrets/">
    The model names a token; it never sees its value.
  </Card>
  <Card title="SSH" href="/control/ssh/">
    Commands on your servers, allowed per host and per command.
  </Card>
</CardGrid>

<CardGrid title="Extend it" :cols="3">
  <Card title="Library" href="/extend/library">
    Signed plugins, skills and MCP servers, with what each may reach.
  </Card>
  <Card title="Plugins" href="/extend/plugins">
    New tools in JavaScript, sandboxed, with only the hosts they declare.
  </Card>
  <Card title="MCP servers" href="/extend/mcp-servers">
    Remote tools over HTTPS, with a token or a sign-in.
  </Card>
</CardGrid>

<CardGrid title="Run it" :cols="3">
  <Card title="Docker" href="/run/docker">
    Compose, a data volume, updates and backups.
  </Card>
  <Card title="Remote access" href="/run/remote-access">
    Use it away from home through a VPN or an HTTPS proxy.
  </Card>
  <Card title="CLI" href="/run/cli">
    Every command of the one binary, from serve to perms.
  </Card>
</CardGrid>

## What's new

<ul class="n-news">
  <li><time>Next release</time><span><strong>A container image.</strong> Releases publish <code>ghcr.io/efuturetoday/nocturn</code> for amd64 and arm64. <a href="./run/docker">Run with Docker</a></span></li>
  <li><time>Next release</time><span><strong>The Library as a shop.</strong> Shelves, a featured row, and each entry's page saying what it may reach before you install it. <a href="./extend/library">Library</a></span></li>
  <li><time>Next release</time><span><strong>Several secret sources.</strong> Connect more than one Vaultwarden collection, and give a server its token from one sheet. <a href="./control/secrets/">Secrets</a></span></li>
  <li><time>Next release</time><span><strong>Mail attachments.</strong> Send workspace files and pictures; list and save what arrives.</span></li>
  <li><time>2026-09-30</time><span><strong>0.4.0: Mail, and one tree for everything.</strong> IMAP and SMTP with sending decided per recipient; plugins, MCP servers and secrets in one permission tree. <a href="./start/fundamentals/permission-tree">The permission tree</a></span></li>
  <li><time>2026-08-14</time><span><strong>0.3.0: The Library.</strong> Every daemon has a Library of signed plugins; workspaces, skills and MCP servers change without a restart.</span></li>
  <li><time>2026-08-07</time><span><strong>0.2.0: A full-screen terminal.</strong> <code>nocturn</code> alone opens a terminal chat.</span></li>
</ul>
