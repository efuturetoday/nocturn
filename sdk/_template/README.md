# Nocturn plugin template

A Nocturn plugin is a sandboxed replacement for an MCP server: a small JS program plus a
`plugin.json` manifest. Its tools reach the assistant as `<plugin>_<tool>` (this template's as
`weather_forecast`). Every effect the code performs (`fetch`, `fs`) goes through a built-in tool,
decided by the permission tree as the model's own call would be: a plugin reaches only the tools
its manifest lists in `uses` and the hosts it lists in `hosts`.

The step-by-step guide is `docs/extend/plugins.md` (on the site: https://efuturetoday.github.io/nocturn/extend/plugins).

## The runtime you get

The guest runs on an embedded QuickJS interpreter with a small prelude (`../nocturn.d.ts`
documents it). Available out of the box:

- **`fetch`** (+ `Response`, `Headers`, `FormData`, `URL`, `URLSearchParams`): GET/HEAD go through
  `http_read`, other methods through `http_write`. Bodies may be a string, an object (JSON),
  `URLSearchParams` (urlencoded) or `FormData` (multipart). Request headers other than
  `Content-Type` are **not** forwarded: Nocturn injects a declared credential at the boundary.
- **`fs`** (node-ish, sync + `fs.promises`) and **`nocturn.fs`** (async): confined to the
  workspace's mount, backed by the `file_*` tools; `mkdir`, streams and the like throw.
- **`btoa`/`atob`, `TextEncoder`/`TextDecoder`, `Buffer`** (utf8/base64/base64url/hex).
- **`nocturn.call(tool, args)`**: any built-in tool by its name (`dns_resolve`, `notify`, …),
  synchronous; a denied effect throws. Helpers wrap the common ones: `nocturn.notify`,
  `nocturn.remind`, `nocturn.now`, `nocturn.resolve`, `nocturn.memory`, `nocturn.knowledge`.

A tool is `(args, ctx) => result` on `globalThis.plugin.tools`, by its name in `plugin.json`.
`ctx.settings` is the plugin's settings, `ctx.profile` the profile fields it was granted. A string
result is returned as it is, anything else as JSON; a thrown error fails the call.

## Authoring options

### 1. Plain JS + JSDoc (default, no build)

Edit `plugin.js`. `// @ts-check` + `tsconfig.json` give you type-checking and autocomplete against
`nocturn.d.ts`, and the file runs as it is.

### 2. TypeScript (bring your own build)

Write `plugin.ts`, then transpile it to the `plugin.js` Nocturn loads:

```sh
esbuild plugin.ts --bundle --format=iife --outfile=plugin.js
# or, without a bundler:
tsc plugin.ts --outFile plugin.js --target ES2020
```

With a bundler you can `import` npm packages; they are inlined into `plugin.js`.

## The manifest (`plugin.json`)

- `tools[]`: each `{name, description, parameters (JSON Schema), target?, readOnly?}`.
- `target`: which arguments name what the tool acts on,
  `{"type": "host"|"path"|"address"|"glob", "args": ["/json/pointer", ...]}`. Nocturn decides them
  before the guest runs; this template maps `/city`, so the owner can allow some cities and be
  asked about the rest.
- `readOnly`: the call changes nothing; a widget's source must be read-only.
- `uses[]`: the built-in tools the guest may call (`["http_read"]`, `["*"]` for all).
- `hosts[]`: the exact hosts the code reaches through those tools.
- `credentials[]` / `oauth[]`: host-injected auth; the guest never sees the token.

## Install

Copy the folder (without `plugin.ts` and this README if you like) to
`nocturn-data/workspaces/<workspace>/extensions/<name>/`, then run `nocturn reload` and
`nocturn ls -w <workspace>`: the plugin is listed with its tools, or named on stderr with the
reason it was skipped.
