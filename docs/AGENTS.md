# Working on the docs

Plain Markdown, rendered by GitHub. Read [`CONVENTIONS.md`](CONVENTIONS.md) and the documentation
skill [`.agents/skills/documentation/SKILL.md`](../.agents/skills/documentation/SKILL.md) before
writing a page.

```sh
sh scripts/check-doc-links.sh                                          # every relative link resolves
go test ./internal/workspace -run TestToolReference -update-tool-docs  # regenerate reference/tools.md
go generate ./catalog/                                                 # regenerate public/catalog.json
```

The one rule: check every claim against the code before writing it. `CLAUDE.md` is a symlink to this
file; edit this one.
