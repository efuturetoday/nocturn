package widget

import (
	"context"
	"encoding/json"
	"fmt"
)

var watchCreate = toolDef{
	name: WatchCreateTool,
	desc: "Make a watch: a tool call the scheduler makes on its own, with a condition on what it reads (changed, threshold, predicate) " +
		"and actions when it holds (notify, create_item, update_item, append_history). It runs only once the owner accepts what it calls; " +
		"a watch on a work item ends with it.",
	schema: watchToolSchema,
	call:   func(e *Engine, _ Templates) func(context.Context, string) (string, error) { return putWatch(e, false) },
}

var watchDelete = toolDef{
	name:   WatchDeleteTool,
	desc:   "Delete a watch by name.",
	schema: nameSchema,
	call: func(e *Engine, _ Templates) func(context.Context, string) (string, error) {
		return func(_ context.Context, args string) (string, error) { return deleteNamed(e, args, KindWatch) }
	},
}

// putWatch makes or replaces a watch the model described whole.
func putWatch(e *Engine, replace bool) func(context.Context, string) (string, error) {
	return func(_ context.Context, args string) (string, error) {
		var w Watch
		if err := json.Unmarshal([]byte(args), &w); err != nil {
			return "", fmt.Errorf("invalid arguments: %w", err)
		}
		w.Template = nil
		rec, err := e.PutWatch(w, "assistant", replace)
		if err != nil {
			return "", err
		}
		return answerMade(e, rec.Spec().Name)
	}
}
