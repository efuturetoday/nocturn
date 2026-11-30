package widget

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/kinds"
)

// ToolKind is the gate Kind of the assistant's widget and watch tools. It has no target: each tool's
// node in the permission tree decides, with this spec's defaults.
const ToolKind = "widget"

// ToolSpec registers ToolKind. Making a widget or a watch is making a standing call that runs on its
// own, so it asks in a chat and for an agent, and a spoken session cannot. What the widget then calls
// is asked of the owner separately: its request, accepted in the app.
var ToolSpec = kinds.Spec{Kind: ToolKind, Attended: kinds.Ask, Unattended: kinds.Ask, Voice: false}

// The tools' names.
const (
	CreateTool      = "widget_create"
	UpdateTool      = "widget_update"
	DeleteTool      = "widget_delete"
	WatchCreateTool = "watch_create"
	WatchUpdateTool = "watch_update"
	WatchDeleteTool = "watch_delete"
)

// toolDef is one of the assistant's widget and watch tools: a file of its own (tool_<name>.go) and an
// entry in toolDefs.
type toolDef struct {
	name, desc string
	schema     string // JSON Schema of its arguments
	call       func(e *Engine, templates Templates) func(context.Context, string) (string, error)
}

// toolDefs are the tools Tools makes, in order.
var toolDefs = []toolDef{widgetCreate, widgetUpdate, widgetDelete, watchCreate, watchUpdate, watchDelete}

// ToolNames lists every tool Tools makes.
func ToolNames() []string {
	out := make([]string, 0, len(toolDefs))
	for _, d := range toolDefs {
		out = append(out, d.name)
	}
	return out
}

// Tools are the assistant's tools over e: create, update and delete widgets and watches. Whatever they
// make waits for the owner to accept its request.
func Tools(e *Engine, templates Templates) ([]agentkit.Tool, error) {
	out := make([]agentkit.Tool, 0, len(toolDefs))
	for _, d := range toolDefs {
		schema, err := agentkit.ParseSchema(json.RawMessage(d.schema))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", d.name, err)
		}
		t, err := agentkit.NewTool(d.name, d.desc, agentkit.ToolFunc(d.call(e, templates)), agentkit.WithSchema(schema))
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

// nameSchema is the arguments of a tool that names one widget or watch.
const nameSchema = `{"type":"object","required":["name"],"properties":{"name":{"type":"string","description":"The widget's or watch's name"}}}`

// Templates finds a plugin's widget template.
type Templates func(plugin, id string) (Template, bool)

// answerMade is what creating answers: the name, whether it waits, and what it asks to call. One made
// from a template the owner accepted, within it, runs at once.
func answerMade(e *Engine, name string) (string, error) {
	req, err := e.Request(name)
	if err != nil {
		return "", err
	}
	status, note := StatusPending, "It runs once the owner accepts what it calls, in the app."
	if e.Covering(name) != "" {
		status, note = StatusIdle, "It runs: the owner accepted its template, and it stays within it."
	}
	b, err := json.Marshal(struct {
		Name   string   `json:"name"`
		Status Status   `json:"status"`
		Calls  []string `json:"calls"`
		Note   string   `json:"note"`
	}{name, status, req.Tools(), note})
	return string(b), err
}

func deleteNamed(e *Engine, args string, want Kind) (string, error) {
	var a struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal([]byte(args), &a); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	rec, ok := e.Get(a.Name)
	if !ok {
		return "", fmt.Errorf("%w: %q", ErrNotFound, a.Name)
	}
	if rec.Kind() != want {
		return "", fmt.Errorf("%q is a %s, not a %s", a.Name, rec.Kind(), want)
	}
	if _, err := e.Delete(a.Name); err != nil {
		return "", err
	}
	return `{"deleted":"` + strings.ReplaceAll(a.Name, `"`, "") + `"}`, nil
}

// The tools' schemas, as JSON Schema: the variants are objects with one key, the kind's name.
const variantNote = `An object with one key, the kind's name, holding its configuration`

const widgetToolSchema = `{"type":"object","required":["name"],"properties":{
 "name":{"type":"string","description":"Lowercase letters, digits, - and _; it names the widget's column in the permission tree"},
 "title":{"type":"string","description":"What the widget is called on screen"},
 "from":{"type":"object","description":"A plugin's widget template","properties":{
   "plugin":{"type":"string"},"id":{"type":"string"},"params":{"type":"object","description":"The template's parameters, as text"}}},
 "source":{"type":"object","description":"The tool call: {tool, args}, a tool that only reads; a string in args may name a parameter as {{param.<name>}}","properties":{
   "tool":{"type":"string"},"args":{"type":"object"}}},
 "refresh":{"type":"object","description":"` + variantNote + `: interval {every: \"15m\", window?: {from: \"06:00\", to: \"09:00\", days?: [\"mon\"…]}}, push {resource, every?}, before {lead: \"1h\", every: \"5m\"} (the item's lead-up)"},
 "map":{"type":"object","description":"Named values read out of the answer: \"$.path[0].field | filter\", or {each: \"$.list[*]\", fields: {name: \"@.field\"}}. Filters: number:N int text upper lower trim truncate:N default:x time date iso minutes hours count first last sum min max avg join"},
 "view":{"type":"object","description":"` + variantNote + `: stat {value, unit?, label?, caption?}, list {items, title, subtitle?, trailing?, badge?, max?}, countdown {at, label?}, status {state, states: {text: ok|info|warn|error}, label?, detail?}, chart {data, spec (Vega-Lite, no data: the records are put in), title?}, drawn by the same renderer as show_chart"},
 "controls":{"type":"array","description":"Each ` + variantNote + `: segment {param, options: [{label, value}]}, picker {param, options | places: true}, drill {label, view}, action {label, source, confirm?}","items":{"type":"object"}},
 "params":{"type":"object","description":"The parameters' starting values, as text"},
 "item":{"type":"string","description":"The work item the widget is shown in"},
 "places":{"type":"array","items":{"type":"string","enum":["chat","item","pinned"]},"description":"Where it may stand; default where it stands now (pinned on Home, or item)"},
 "runs":{"type":"string","enum":["background","watched"],"description":"background (default) or watched: only while a device has it on screen"},
 "size":{"type":"string","enum":["small","wide","tall"],"description":"How much of Home it takes: small (half a line; stat, countdown, status), wide (a line; any), tall (a line, taller; list, chart). Left out: its view's default (small for stat, countdown, status; wide for list, chart), or on an update its size now"}
}}`

const watchToolSchema = `{"type":"object","required":["name","title","source","refresh","map","when","then"],"properties":{
 "name":{"type":"string","description":"Lowercase letters, digits, - and _; it names the watch's column in the permission tree"},
 "title":{"type":"string"},
 "source":{"type":"object","description":"The tool call: {tool, args}, a tool that only reads","properties":{"tool":{"type":"string"},"args":{"type":"object"}}},
 "refresh":{"type":"object","description":"` + variantNote + `: interval {every, window?}, push {resource, every?}, before {lead, every}"},
 "map":{"type":"object","description":"Named values read out of the answer, as for widget_create"},
 "when":{"type":"object","description":"` + variantNote + `: changed {value}, threshold {value, below | above, everyRun?}, predicate {all | any: [{value, op: eq|ne|lt|le|gt|ge|contains|in, to}], everyRun?}"},
 "then":{"type":"array","description":"Each ` + variantNote + `: notify {title?, message}, create_item {type, title, body?, status?}, update_item {status?, fields?}, append_history {line}. Text may name values as {name}","items":{"type":"object"}},
 "params":{"type":"object"},
 "item":{"type":"string","description":"The work item the watch follows; it ends with it"}
}}`
