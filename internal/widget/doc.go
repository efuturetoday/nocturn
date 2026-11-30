// Package widget is the engine of widgets and watches (ADR-38): standing tool calls the scheduler
// makes on its own. Both are a description, never code: a source (any tool with fixed arguments), a
// refresh (when), and a mapping of the answer to named values. A widget then draws a view of them
// with controls; a watch decides a condition on them and acts. One loop runs both (Engine, behind the
// runnable interface); only what follows a run differs.
//
// # Extension points
//
// Views, controls, refreshes, conditions and actions are registries of small implementations
// (Kinds, Builtin): each is an interface, each kind one file with its configuration and its code, and
// a line in Builtin. A spec names a kind as a one-key object ({"stat": {...}}, Variant), so a new kind
// changes neither the wire nor the engine.
//
//	views       stat, list, countdown, status, chart (a block for the rich-output chart renderer)
//	controls    segment, picker (options or the household's places), drill, action
//	refreshes   interval (with a daily window), push (MCP resource subscriptions, Pusher), before (an item)
//	conditions  changed, threshold, predicate
//	actions     notify, create_item, update_item, append_history (through Items)
//
// The mapping (Mapping, Expr) is a selector language over the answer plus pure filters, and lookups
// of what the answer says in a table of the template's own words: it reads, bounded in length, steps,
// results and output, and never runs anything.
//
// A glance (stat, countdown, status) may carry a glyph, a Lucide icon, and an ambience, one of a fixed
// set (Decor, IsGlyph, Ambients), named in its view or chosen by a lookup whose every word is valid.
//
// # Permission
//
// A widget runs as the holder widget:<name>, a watch as watch:<name> (permtree.Widget, permtree.Watch),
// whose columns start with nothing. A source is a tool that declares it only reads (Config.ReadOnly);
// an action key may call any. What one can call is enumerated, never guessed (Request: the source
// with every value a control may set, and each action key's call); the owner accepts that and the
// workspace writes the rules; until the request as it is now is accepted, nothing runs. The engine
// makes every call through a Caller, the workspace's toolset under its permission tree: a refresh is
// unattended (an Ask is refused), an action key is a person's and may ask them.
//
// A plugin's template is accepted once instead (ADR-40): its Definition is every call any widget made
// from it can make, each parameter over its declared values, with its shortest interval, when it runs
// and where it may stand (Declared). While the definition the owner accepted is the template's now and
// covers a widget made from it (Definition.Covers), the widget runs under the template's holder,
// widget:<plugin>/<template> (TemplateHolder), with no acceptance of its own.
//
// # Plugins and work items
//
// A plugin declares widget templates in plugin.json (Template): a widget whose source is one of its
// own tools and whose parameters are a form (internal/form). Work items (ADR-32) are reached through
// the Items port; NoItems stands in until they are wired.
package widget
