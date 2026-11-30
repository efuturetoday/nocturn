#!/bin/sh
# Checks every relative link in the Markdown GitHub renders and the docs site does not: the README,
# the pages beside it that link into the docs, and docs/'s own AGENTS.md, CONVENTIONS.md and
# README.md. The site's pages (docs/**, built by VitePress) are checked by its build, which fails on
# a dead link. A link must reach a file or folder of the repository, and a link to a heading
# (file.md#heading or #heading) must name a heading that file has, as GitHub slugs it.
#
# Usage: sh scripts/check-doc-links.sh [file.md ...]   (default: the list below)
# Exit 0: every link resolves. Exit 1: each broken link is printed as "file: target (why)".
#
# One awk pass over everything, because a process per link is slow: the first input is the list of
# the repository's files (tracked and new, ignored ones left out), the rest are the pages.
set -eu
export LC_ALL=C # bytes, not characters: macOS awk fails on some UTF-8 in tolower

cd "$(dirname "$0")/.."

if [ $# -gt 0 ]; then
	pages=$*
else
	pages="README.md SECURITY.md CONTRIBUTING.md examples/README.md sdk/_template/README.md docs/AGENTS.md docs/CONVENTIONS.md docs/README.md"
fi

list=$(mktemp)
trap 'rm -f "$list"' EXIT
git ls-files --cached --others --exclude-standard >"$list"

# shellcheck disable=SC2086 # the page list is split on purpose
awk -v list="$list" '
	# normalise: resolve "." and ".." in a path relative to the repository root.
	function normalise(p,   n, parts, out, i, k) {
		n = split(p, parts, "/")
		k = 0
		for (i = 1; i <= n; i++) {
			if (parts[i] == "" || parts[i] == ".") continue
			if (parts[i] == "..") { if (k > 0) k--; else return "../"; continue }
			out[++k] = parts[i]
		}
		p = ""
		for (i = 1; i <= k; i++) p = p (i > 1 ? "/" : "") out[i]
		return p
	}
	# slug: the anchor GitHub gives a heading.
	function slug(h,   out, i, c) {
		sub(/^#+[ \t]+/, "", h)
		sub(/[ \t]+#+[ \t]*$/, "", h)
		h = tolower(h)
		out = ""
		for (i = 1; i <= length(h); i++) {
			c = substr(h, i, 1)
			if (c ~ /[a-z0-9_-]/) out = out c
			else if (c == " ") out = out "-"
			else if (c ~ /[^\001-\177]/) out = out c
		}
		return out
	}
	BEGIN {
		while ((getline line < list) > 0) {
			exists[line] = 1
			# every folder on the way is a target too
			while (sub(/\/[^\/]*$/, "", line)) exists[line] = 1
		}
		close(list)
	}
	FNR == 1 { fence = 0; read[FILENAME] = 1; dir = FILENAME; if (!sub(/\/[^\/]*$/, "", dir)) dir = "" }
	/^```/ { fence = !fence; next }
	fence { next }
	/^#+[ \t]/ {
		s = slug($0)
		n = seen[FILENAME, s]++
		anchor[FILENAME, (n ? s "-" n : s)] = 1
	}
	{
		line = $0
		while (match(line, /<a (id|name)="[^"]+"/)) {
			t = substr(line, RSTART, RLENGTH); sub(/^[^"]*"/, "", t); sub(/"$/, "", t)
			anchor[FILENAME, t] = 1
			line = substr(line, RSTART + RLENGTH)
		}
		line = $0
		gsub(/`[^`]*`/, "", line)
		while (match(line, /\]\([^) ]+( "[^"]*")?\)/)) {
			t = substr(line, RSTART + 2, RLENGTH - 3); sub(/ ".*$/, "", t)
			links[++nlinks] = FILENAME SUBSEP dir SUBSEP t
			line = substr(line, RSTART + RLENGTH)
		}
		while (match(line, /(src|href)="[^"]+"/)) {
			t = substr(line, RSTART, RLENGTH); sub(/^[a-z]+="/, "", t); sub(/"$/, "", t)
			links[++nlinks] = FILENAME SUBSEP dir SUBSEP t
			line = substr(line, RSTART + RLENGTH)
		}
	}
	END {
		bad = 0
		for (i = 1; i <= nlinks; i++) {
			split(links[i], l, SUBSEP)
			file = l[1]; d = l[2]; t = l[3]
			if (t ~ /^(https?|mailto|tel):/) continue
			path = t; frag = ""
			if (index(t, "#")) { path = substr(t, 1, index(t, "#") - 1); frag = substr(t, index(t, "#") + 1) }
			if (path == "") target = file
			else if (path ~ /^\//) target = normalise(path)
			else target = normalise((d == "" ? "" : d "/") path)
			if (!(target in exists)) { printf "%s: %s (no such file)\n", file, t; bad = 1; continue }
			if (frag != "" && target ~ /\.md$/ && !((target, frag) in anchor)) {
				if (!(target in read)) {
					# a page linked to but not checked itself: read its headings now
					read[target] = 1; f2 = 0
					while ((getline row < target) > 0) {
						if (row ~ /^```/) { f2 = !f2; continue }
						if (f2) continue
						if (row ~ /^#+[ \t]/) { s = slug(row); n = seen[target, s]++; anchor[target, (n ? s "-" n : s)] = 1 }
						while (match(row, /<a (id|name)="[^"]+"/)) {
							a = substr(row, RSTART, RLENGTH); sub(/^[^"]*"/, "", a); sub(/"$/, "", a)
							anchor[target, a] = 1; row = substr(row, RSTART + RLENGTH)
						}
					}
					close(target)
				}
				if (!((target, frag) in anchor)) { printf "%s: %s (no such heading)\n", file, t; bad = 1 }
			}
		}
		if (bad) { print "broken documentation links found" > "/dev/stderr"; exit 1 }
		print "documentation links ok"
	}
' $pages
