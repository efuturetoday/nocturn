package widget

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// widgetArgs is what widget_create and widget_update take: a whole widget, or a template to make it
// from, and the size it stands at on Home.
type widgetArgs struct {
	Widget
	From *TemplateRef `json:"from,omitempty"`
	Size Size         `json:"size,omitempty"`
}

var widgetCreate = toolDef{
	name: CreateTool,
	desc: "Make a widget: a tool call shown as a small view on the home panel or inside a work item, refreshed on its own. " +
		"Give either from {plugin, id, params} (a plugin's template) or the whole widget: source {tool, args} (a tool that only reads), refresh, map, view, controls. " +
		"It runs once the owner accepts what it calls; one from a template the owner accepted with its plugin runs at once. " +
		"size is how much of Home it takes (small: half a line, for stat, countdown, status; wide: a line; tall: a line, taller, for list and chart); left out, its view's default.",
	schema: widgetToolSchema,
	call: func(e *Engine, t Templates) func(context.Context, string) (string, error) {
		return putWidget(e, t, false)
	},
}

var widgetUpdate = toolDef{
	name:   UpdateTool,
	desc:   "Replace a widget by name with a new description (same arguments as widget_create). Its request waits for the owner again; it keeps its place on Home, and its size unless size is given.",
	schema: widgetToolSchema,
	call: func(e *Engine, t Templates) func(context.Context, string) (string, error) {
		return putWidget(e, t, true)
	},
}

var widgetDelete = toolDef{
	name:   DeleteTool,
	desc:   "Delete a widget by name.",
	schema: nameSchema,
	call: func(e *Engine, _ Templates) func(context.Context, string) (string, error) {
		return func(_ context.Context, args string) (string, error) { return deleteNamed(e, args, KindWidget) }
	},
}

// putWidget makes or replaces a widget from what the model wrote: a template and its parameters, or a
// whole description. Provenance is the template's to say, never the model's.
func putWidget(e *Engine, templates Templates, replace bool) func(context.Context, string) (string, error) {
	return func(_ context.Context, args string) (string, error) {
		var a widgetArgs
		if err := json.Unmarshal([]byte(args), &a); err != nil {
			return "", fmt.Errorf("invalid arguments: %w", err)
		}
		w := a.Widget
		w.Template = nil
		if a.From != nil {
			if templates == nil {
				return "", errors.New("no plugin offers widget templates here")
			}
			t, ok := templates(a.From.Plugin, a.From.ID)
			if !ok {
				return "", fmt.Errorf("no widget template %s/%s", a.From.Plugin, a.From.ID)
			}
			inst, err := t.Instantiate(e.Kinds(), a.From.Plugin, a.Name, a.From.Params)
			if err != nil {
				return "", err
			}
			if a.Title != "" {
				inst.Title = a.Title
			}
			inst.Item = a.Item
			w = inst
		}
		rec, err := e.PutWidgetAt(w, "assistant", replace, a.Size)
		if err != nil {
			return "", err
		}
		return answerMade(e, rec.Spec().Name)
	}
}
