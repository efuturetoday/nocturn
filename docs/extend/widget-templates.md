---
type: reference
---

# Widget templates

A widget template is a widget a plugin ships for Home: one read-only call of the plugin's own tool, a
refresh rule, and a way to draw the answer. A person picks it under **New widget**, fills in its
parameters, and accepts what it will call.

<div class="n-shots">
  <Shot name="widget-new" alt="The sheet New widget: the templates of the installed plugins, each with its view kind, its plugin and what it shows." />
</div>

Templates live in a plugin's `plugin.json`, beside `tools`. This one, from the `open-meteo` plugin in
the repository's catalog, shows the temperature at a place with a sky glyph:

```json [plugin.json]
"widgets": [
  {
    "id": "now",
    "title": "Temperature now",
    "description": "The temperature at a place now, and what the sky is doing.",
    "params": {
      "type": "object",
      "properties": { "place": { "type": "string", "title": "Place", "default": "home", "maxLength": 64 } }
    },
    "source": { "tool": "forecast", "args": { "place": "{{param.place}}", "span": "hours" } },
    "refresh": { "interval": { "every": "30m" } },
    "places": ["chat", "pinned"],
    "map": {
      "temp": "$.now.temp | number:1",
      "text": "$.now.text",
      "sky": { "lookup": ["$.now.code", "$.now.day"], "table": { "0, 1": "clear", "3": "cloudy", "61, 63, 65": "rain" } }
    },
    "view": { "stat": { "value": "temp", "unit": "°C", "caption": "text", "glyph": { "from": "sky" } } },
    "controls": [{ "picker": { "param": "place", "places": true } }],
    "demo": { "place": "home", "now": { "temp": 7.4, "code": 61, "day": 1, "text": "Light rain" } }
  }
]
```

## Fields

| Field | Meaning |
|---|---|
| `id` | `a-z0-9_-`, up to 32 characters, unique in the plugin |
| `title`, `description` | what the picker and the Library show |
| `params` | a form schema: what the person chooses when adding it |
| `source` | `tool`: one of the plugin's own tools, which must be `readOnly`; `args`, where <code v-pre>{{param.&lt;name&gt;}}</code> inserts a parameter |
| `refresh` | `interval` (`every`, at least `1m`, optional `window` with `from`, `to`, `days`), `push`, or `before` (`lead`, `every`) |
| `map` | the values the view reads out of the tool's answer |
| `view` | how it is drawn: one of the kinds below |
| `controls[]` | up to six: `segment`, `picker`, `drill`, `action` |
| `places[]` | where it may stand: `pinned` (Home, the default), `chat`, `item` |
| `runs` | `background` (the default) or `watched` |
| `demo` | a sample answer; the Library draws previews from it |

## Views

| Kind | Fields |
|---|---|
| `stat` | `value`, `unit`, `label`, `caption`, `noTrend`, `glyph`, `ambient` |
| `list` | `items`, `title`, `subtitle`, `trailing`, `badge`, `max` |
| `countdown` | `at`, `label`, `caption`, `glyph`, `ambient` |
| `status` | `state`, `states`, `otherwise`, `label`, `detail`, `glyph`, `ambient` |
| `chart` | `data`, `spec` (Vega-Lite), `title` |

A `glyph` is one of `clear`, `clear-night`, `partly-cloudy`, `partly-cloudy-night`, `cloudy`, `fog`,
`drizzle`, `rain`, `snow`, `thunderstorm`, `train`, `fuel`, `parcel`, `alert`. An `ambient` moves
behind the figure: `rain`, `drizzle`, `snow`, `storm`, `sun` or `fog`. Either is fixed, or
`{ "from": "<mapped value>" }`.

## Mapping

A mapped value is a path into the answer, then filters:

```text
$.now.temp | number:1
$.stations[*].price | min
$.departures[0].when | time
```

`$` is the answer, `@` the current element; steps are `.name`, `[i]`, `[*]` and `["name"]`. Filters:
`number`, `int`, `text`, `upper`, `lower`, `trim`, `truncate`, `default`, `time`, `date`, `iso`,
`minutes`, `hours`, `count`, `first`, `last`, `sum`, `min`, `max`, `avg`, `join`.

Besides a string, a value can be `{ "each": …, "fields": …, "max": … }` for a list, or
`{ "lookup": …, "table": …, "otherwise": … }` to turn codes into words or glyphs.

## Rules

- **The source only reads.** A tool without `readOnly: true` cannot feed a widget.
- **A parameter that reaches a target has fixed values.** A free text that becomes a host or a path
  is refused: give it an `enum`, a control's options, or the household's places, so the owner sees
  every value the widget may ask for.
- **Accepted once.** Installing a plugin accepts its templates' requests; a widget made from one asks
  nothing more. The plugin's page shows each as accepted or waiting.

A template that does not hold up is skipped, and `nocturn ls -w <workspace>` names it with the reason.

## Related

- [Plugins](plugins.md)
- [Widgets](../work/widgets.md)
