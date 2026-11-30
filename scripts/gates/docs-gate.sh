#!/bin/sh
# Refuses a commit that changes only code, until the documentation question has been answered.
#
# Exit 0: nothing staged under internal/ or cmd/, docs are staged too, or this exact file set was
# already presented once.
# Exit 1: the reason is on stdout.
set -eu

files=$(git diff --cached --name-only --diff-filter=ACMRD 2>/dev/null || true)
src=$(printf '%s\n' "$files" | grep -E '^(internal|cmd)/' || true)
docs=$(printf '%s\n' "$files" | grep -E '^docs/' || true)
[ -n "$src" ] || exit 0
[ -z "$docs" ] || exit 0

stamp="$(git rev-parse --git-dir)/docs-gate-stamp"
hash=$(printf '%s' "$files" | shasum | cut -d' ' -f1)
if [ -f "$stamp" ] && [ "$(cat "$stamp")" = "$hash" ]; then
	exit 0
fi
printf '%s' "$hash" >"$stamp"

cat <<EOF
This commit changes code and no documentation:
$src

Check whether ANY documentation needs updating, not just the reference. The docs are a few short
plain Markdown pages under docs/ (getting-started, tour, how-it-works, how-to/, reference/), indexed
in docs/README.md. Follow .agents/skills/documentation/SKILL.md and docs/CONVENTIONS.md.
docs/reference/tools.md is generated: after changing a tool run
go test ./internal/workspace -run TestToolReference -update-tool-docs. Check links with
sh scripts/check-doc-links.sh. Agent-facing knowledge lives in .agents/docs/ and ADRS.md and counts too.

Document ONLY the concrete changes of this commit, OR briefly justify why none are needed for
exactly these changes. Then run git commit again — the same staged content is not blocked twice.
EOF
exit 1
