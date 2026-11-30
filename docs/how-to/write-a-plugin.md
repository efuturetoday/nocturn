# How to write a plugin or a widget template

This guide writes a small plugin that gives the assistant a new tool, adds a widget template people
can put on Home, and loads both into a workspace. It assumes nocturn is installed, the workspace
`main` exists, and you can write a little JavaScript.

To teach the assistant a way of using the tools it already has, write a skill instead: a folder
under `nocturn-data/workspaces/main/extensions/` with a `SKILL.md` whose frontmatter has a `name`
and a `description` (when to use it) and whose body is the instructions. Run `nocturn reload`; it
appears on the `skills:` line. A skill grants nothing new.

## 1. Declare the plugin

A plugin is a folder with a `plugin.json` and a `plugin.js`. The folder name is its name.

```bash
mkdir -p nocturn-data/workspaces/main/extensions/weather
```

`nocturn-data/workspaces/main/extensions/weather/plugin.json`:

```json
{
  "name": "weather",
  "version": "1",
  "tools": [
    {
      "name": "now",
      "description": "Current temperature and conditions in a city.",
      "parameters": {
        "type": "object",
        "properties": { "city": { "type": "string", "description": "City name, e.g. Berlin" } },
        "required": ["city"]
      },
      "target": { "type": "glob", "args": ["/city"] },
      "readOnly": true
    }
  ],
  "uses": ["http_read"],
  "hosts": ["wttr.in"]
}
```

- The tool reaches the model as `weather_now`.
- `uses` lists the built-in tools the code may call, `hosts` the only hosts it may reach.
- `target` names the argument the tool acts on, so you can allow some cities and be asked about
  others. `readOnly` says a call changes nothing; a widget's source must be read-only.
- An unknown field is an error.

## 2. Write the code

`nocturn-data/workspaces/main/extensions/weather/plugin.js`:

```js
// @ts-check
globalThis.plugin = {
  tools: {
    now: async (args) => {
      const r = await fetch("https://wttr.in/" + encodeURIComponent(args.city) + "?format=j1");
      if (!r.ok) throw new Error("weather lookup failed: " + r.status);
      const c = (await r.json()).current_condition[0];
      return { temp: Number(c.temp_C), text: c.weatherDesc[0].value.trim() };
    },
  },
};
```

A tool is `(args, ctx) => result`, by its name in `plugin.json`; `ctx.settings` and `ctx.profile`
are the plugin's settings and the profile fields it was granted. It returns a string, or an object
sent as JSON; a thrown error fails the call with its message. `fetch` goes through `http_read`,
decided as if the model had called it; `nocturn.call("<tool>", args)` calls any tool in `uses` by
its name. `sdk/nocturn.d.ts` types the whole runtime for `// @ts-check`, and `sdk/_template/` is a
plugin to copy.

## 3. Add a widget template

Add a `widgets` array to `plugin.json`, beside `tools`:

```json
"widgets": [
  {
    "id": "now",
    "title": "Weather now",
    "params": {
      "type": "object",
      "properties": {
        "city": { "type": "string", "title": "City", "enum": ["Berlin", "Hamburg", "Munich"], "default": "Berlin" }
      }
    },
    "source": { "tool": "now", "args": { "city": "{{param.city}}" } },
    "refresh": { "interval": { "every": "30m" } },
    "places": ["pinned"],
    "map": { "temp": "$.temp | number:0", "text": "$.text" },
    "view": { "stat": { "value": "temp", "unit": "°C", "caption": "text" } },
    "demo": { "temp": 7, "text": "Light rain" }
  }
]
```

- `source` calls one of the plugin's own read-only tools, by its name in `plugin.json`.
- `map` reads values out of the tool's answer; the `view` (`stat`, `list`, `countdown`, `status` or
  `chart`) names only mapped values.
- A parameter that reaches the tool's `target` needs fixed values (an `enum`, a control's options or
  the household's places), so the owner sees every city the widget may ask for.
- `demo` is a sample answer; the Library draws the widget from it before anyone installs.

## 4. Load and check it

```bash
nocturn reload
nocturn ls -w main
```

You should see `weather (weather_now)` on the `plugins:` line. A plugin or template that does not hold up is
skipped, and `nocturn ls` names it on stderr with the reason, for example
`parameter "city" reaches weather_now's target and takes any value`.

## 5. Try it

- **The tool:** ask "What is the weather in Berlin?". The first request to `wttr.in` asks you.
- **The widget:** on Home, tap **New widget**, pick **Weather now**, choose a city and tap **Add and
  review**. The sheet lists the calls the widget makes; **Hold to accept**. It refreshes at once.

Agents, voice and paired devices get none of the plugin's tools until you allow them under
`plugin/weather/now` ([The permission tree](../tour.md#the-permission-tree)).

## A key for a service

Never put a key in `plugin.js`. Declare it in `plugin.json`, and nocturn adds it to requests to that
host; the code never sees it:

```json
"credentials": [
  { "name": "apikey", "host": "api.example.com", "header": "Authorization", "prefix": "Bearer " }
]
```

The host must be in `hosts`. Store the value as in
[How to give a server its token](give-a-server-its-token.md) (`nocturn secret set weather/apikey`).

See also: [Extensions and the Library](../tour.md#extensions-and-the-library) ·
[Home widgets](../tour.md#home-widgets) · [Tools](../reference/tools.md)
