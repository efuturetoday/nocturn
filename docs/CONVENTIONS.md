# Documentation conventions

The docs are a [VitePress](https://vitepress.dev) site in `docs/`, served at
<https://efuturetoday.github.io/nocturn/> (base `/nocturn/`). This page is binding for every page.
The documentation skill, [`.agents/skills/documentation/SKILL.md`](../.agents/skills/documentation/SKILL.md)
(Diátaxis), decides what TYPE a page is; this page decides where it goes and how it reads. The model
is Vercel's documentation.

## Organised by product area, not by doc type

The sidebar is grouped by what a person uses, never by Diátaxis type. Inside an area, the overview,
quickstart, how-tos, reference and troubleshooting stand in one group.

| Area | Folder | Pages |
|---|---|---|
| Start | `start/` | Getting started (one page), Fundamentals (`fundamentals/`: three concepts), Homelab checklist |
| Talk | `talk/` | Chat, Voice |
| Know | `know/` | Persona, Memory, Knowledge, Files |
| Work | `work/` | Work items, Mail, Automations, Widgets |
| Control | `control/<area>/` | Approvals, Permissions, Secrets, SSH: each a folder of its own |
| Extend | `extend/` | Library, Skills, Plugins, MCP servers, Widget templates |
| Run | `run/` | Docker, Workspaces, Remote access, Updates, Configuration, CLI |

The sidebar lives in `.vitepress/config.mts`. A new page goes into its area's group there; a page
that fits no area needs a reason.

**A page name names one thing.** No "&" and no "and" in a sidebar entry, a page title or a card's
name: "Secrets", not "Secrets & Vaultwarden". The second thing is a section or a page inside it.

## The type is a tag

Every page starts with frontmatter naming its type, which the theme shows above the title:

```yaml
---
type: overview      # overview | tutorial | how-to | reference | explanation | troubleshooting
---
```

`tutorial` is shown as "Quickstart", `explanation` as "Concept". One page, one type.

## The anatomy of an area

Every area overview, small or large, has the same parts in this order:

1. **One sentence** saying what it is.
2. **Examples at once**, before any explanation. Vercel opens with code; we open with the app: a
   screenshot (`<Shot>`, light and dark) and three example prompts (`<Ask q="…">what happens</Ask>`).
3. **Bullets with bold lead-ins**: "**Values the model never sees.** The model names a secret…".
4. **How it works**, with a diagram.
5. **Explore `<area>`**: a card grid of the area's pages.
6. **Related** links.

Then, as the area needs them: a quickstart, how-tos (named by the task: "Allow a tool for an
agent"), a reference ("Approval reference"), and "Troubleshooting". Smaller areas have fewer pages,
never another overview shape.

**Getting started is one page.** Short steps, each a heading and one short block. Variants go into
tabs (`::: code-group`), Docker first. It ends with "Next steps" as cards. **Fundamentals** is an
index of three concept cards.

**The home page** has the hero, a strip of facts, three copy-paste quickstart blocks, card groups by
task (each card a bold name, a one-line benefit, "Learn more →"), and "What's new" with dated items
from the changelog. A fact on the home page is measured, not estimated (the download size: build
with the release workflow's flags, archive, round).

## Writing

- **Second person; imperative in steps.** "Tap **Review**." "Run `nocturn reload`."
- **Sentences of 12 to 22 words**, plain and unhyped in how-tos and references. No marketing, no
  emoji, no exclamation marks.
- **UI labels in bold, exactly as the app writes them** (`**Hold to allow**`, `**Always ask**`);
  identifiers, commands, paths and hosts in code.
- **Code blocks name their file**: ` ```ini [.env] `, ` ```yaml [compose.yaml] `.
- **Callouts are short**: `::: tip` and `::: warning`, two or three lines.
- **Tables** for comparisons, options, limits and outcomes.
- **Links are relative Markdown links with `.md`** (`../permissions/reference.md`); the build fails
  on a dead one. Card `href`s are site paths (`/control/ssh/`) and are not checked by the build:
  check them by hand.
- **No private data.** Example hosts (`home.example`), example people (Alice, Bob, Sam).

## Content must be true

- **Document the code in this repository, not a design of it.** Check every command, flag,
  variable, default, path and UI label against `cmd/`, `internal/`, `agentkit/` and
  `mobile/src/app`. If code and docs disagree, the code wins.
- **Nothing on the roadmap is described as done.** A page still to be written says so in one line.
- An example prompt describes what really happens, with the setup it needs said in the text.

## Visuals

- **Screenshots** come from the app's demo mode only (**Look around with sample data**): 390 px wide
  at 2x for a phone, 1440 px at 1x for a desktop, in light AND dark, as WebP well under 100 KB, in
  `public/images/<name>-light.webp` and `<name>-dark.webp`. Show them with
  `<Shot name="<name>" alt="…" />` (add `wide` for a desktop shot; wrap several in
  `<div class="n-shots">`). Look at every shot for anything private before committing it.
- **Diagrams** are ` ```mermaid ` blocks, drawn by `<Mermaid>` in the site's colours, light and dark.
  Prefer a short `sequenceDiagram`; labels of two to four words; no diamonds with sentences in them.
  A diagram is shown at its natural size and scrolls when it is wider than the column. When one does
  not read well at 390 px and at 1440 px, use a numbered list instead.

## The theme

The default theme in the app's "Instrument" look (`.agents/docs/app-design/a-spec.md`):
`.vitepress/theme/style.css` maps the app's tokens (`mobile/src/theme/1-primitives.css`,
`2-semantic.css`) onto VitePress's variables. Stone neutrals; green, amber and red only as state
LEDs and bars; IBM Plex Sans and Mono from `@fontsource` (no CDN); hairlines, square corners, no
shadows. Components in `.vitepress/theme/components/`: `Card`, `CardGrid`, `Shot`, `Ask`, `Mermaid`.
Keep the customisation to variables and these small components. `public/icon.svg` is a copy of
`mobile/public/icon.svg`.

## Generated pages

`control/permissions/tools.md` is generated from the built-in tools themselves (name, description,
argument schema) and the permission tree's defaults: one table per group of tools, each tool's schema
folded beneath it. Never edit it; change the tool and run
`go test ./internal/workspace -run TestToolReference -update-tool-docs`. The test fails when the page
is stale, and when a new tool is in no group (`toolGroups` in `internal/workspace/toolref_test.go`).

## What GitHub Pages serves

`.github/workflows/docs.yml` builds the site and publishes `docs/.vitepress/dist`. `docs/public/` is
VitePress's public folder: its files land at the site's root as they are. Besides the screenshots:

- `catalog.json`, the Library every daemon loads by default (generated by `go generate ./catalog/`;
  `catalog/catalog_test.go` checks it lands where `library.DefaultURL` points);
- `qr/`, the TestFlight and Android QR codes the README shows;
- `android/`, which sends a browser to the APK of the newest `mobile-v*` release (the address the
  Android QR code and every Android link use, since GitHub's "latest" release is the daemon's).

The QR codes are made with the `qrcode` npm package at error correction M, 14 px a module and a quiet
zone of 2, captioned beneath with the address they encode (see `testflight.svg`); the PNG is the SVG
drawn at its own size. `node scripts/check-qr.mjs` reads each code back and checks its caption, that
the README links it, and that a Pages address is a file of `docs/public`.
