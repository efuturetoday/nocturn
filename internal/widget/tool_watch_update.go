package widget

import "context"

var watchUpdate = toolDef{
	name: WatchUpdateTool,
	desc: "Replace a watch by name with a new description (same arguments as watch_create). Its request waits for the owner again, " +
		"and what it last read is dropped.",
	schema: watchToolSchema,
	call:   func(e *Engine, _ Templates) func(context.Context, string) (string, error) { return putWatch(e, true) },
}
