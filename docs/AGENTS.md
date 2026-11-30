# Working on the docs

The docs are a VitePress site in this folder, published to <https://efuturetoday.github.io/nocturn/>
by `.github/workflows/docs.yml`. Read [`CONVENTIONS.md`](CONVENTIONS.md) before writing a page: it is
the style guide and the layout. The documentation skill
[`.agents/skills/documentation/SKILL.md`](../.agents/skills/documentation/SKILL.md) decides a page's
type, which goes into its frontmatter.

```sh
cd docs && npm ci --ignore-scripts                                     # once
npx vitepress dev . --port 5180                                        # http://localhost:5180/nocturn/
npm run docs:build                                                     # the build fails on a dead link
go test ./internal/workspace -run TestToolReference -update-tool-docs  # regenerate control/permissions/tools.md
go generate ./catalog/                                                 # regenerate public/catalog.json
sh scripts/check-doc-links.sh                                          # links of the README and of these files
```

The one rule: check every claim against the code before writing it. Screenshots come from the app's
demo mode, never from a real workspace. `CLAUDE.md` is a symlink to this file; edit this one.
