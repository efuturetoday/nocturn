#!/bin/sh
# Builds the browser demo (the `demo-site` configuration: the app in demo mode, hash routing, base
# href /nocturn/demo/) and copies it into <outdir>, which is served as https://<owner>.github.io/nocturn/demo/.
# The docs workflow runs it into the folder it publishes. Usage: sh mobile/scripts/build-demo-site.sh <outdir>
set -eu

if [ $# -ne 1 ]; then
  echo "usage: $0 <outdir>" >&2
  exit 2
fi

mkdir -p "$1"
out=$(cd "$1" && pwd)
cd "$(dirname "$0")/.."

# --ignore-scripts as in _build-web.yml: every native dependency resolves a prebuilt package.
[ -d node_modules ] || npm ci --ignore-scripts

npm run build:demo-site
cp -R dist/demo-site/browser/. "$out/"
echo "demo site in $out"
