package widget

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"
)

// The five extension points of the engine. Each is an interface with small implementations in a
// file of their own, registered by name in Builtin; the engine only ever talks to the interfaces.

// Frame is what a view renders and a condition decides from: the values of this run and of the run
// before it.
type Frame struct {
	Values      Values
	Previous    Values
	HasPrevious bool
	Now         time.Time
	Loc         *time.Location
}

// View turns a frame into the view model a surface draws. Which models exist is the set of views; a
// surface knows a view by its kind's name.
type View interface {
	// Validate refuses a view that names values the mapping does not produce.
	Validate(m Mapping) error
	// Render is the view model of a frame, sent to a surface as JSON.
	Render(f Frame) (any, error)
}

// Env is what the household lets a widget show and choose from: the names of its places (a picker
// over them) and its time zone.
type Env struct {
	Places []string
	Loc    *time.Location
}

// Control is a thing on a widget a person uses: a segment or a picker that sets a parameter of the
// source, a drill-in to a detail, an action key that calls a tool.
type Control interface {
	// Choices are the parameters it sets and every value each may take. The widget's request covers
	// the source with each of them, so a choice never makes a call the owner did not accept.
	Choices(env Env) map[string][]string
	// Calls are the tool calls it can set off, their arguments naming parameters as the source's do.
	Calls() []Source
	// Model is what a surface shows of it, at the parameters now set.
	Model(env Env, params map[string]string) any
	// Use carries out one use of it, with the input a surface sent.
	Use(ctx context.Context, u Use, input json.RawMessage) (any, error)
}

// Use is what a control may do when it is used: read and set the widget's parameters, call a tool
// through the permission tree for a person who is there, and render another view of the values.
type Use interface {
	Env() Env
	Params() map[string]string
	SetParam(name, value string) error
	Call(ctx context.Context, src Source) (string, error)
	Render(v Variant) (any, error)
}

// Clock is what a refresh decides its times by: the time zone wall times are in, the work items, and
// the one the widget or the watch belongs to.
type Clock struct {
	Loc   *time.Location
	Items Items
	Item  string
}

// Refresh says when a widget or a watch runs.
type Refresh interface {
	// Next is when a run that last ran at last (zero: never) is due, seen at now. Zero means not
	// until something changes (outside every window, the item it waits for gone).
	Next(c Clock, last, now time.Time) time.Time
	// Every is the shortest gap between two runs it asks for, held against the limits.
	Every() time.Duration
}

// Pushed is a refresh that a source can also push: an MCP server's resource subscription telling
// the engine a value changed. The engine subscribes through its Pusher, when it has one, and runs at
// once on a push; Next stays the fallback.
type Pushed interface {
	Refresh
	Resource() string
}

// Observation is what a watch decides on: the frame of this run.
type Observation = Frame

// Condition is when a watch acts.
type Condition interface {
	Validate(m Mapping) error
	Holds(o Observation) bool
}

// ActionEnv is what a watch's action may reach: the notifier, the work items, and the item the watch
// belongs to.
type ActionEnv struct {
	Watch  string
	Title  string
	Item   string
	Items  Items
	Notify Notifier
	// Link makes id the watch's item, for an action that creates the item it then follows.
	Link func(id string)
}

// Notifier tells the household something, out of band.
type Notifier func(ctx context.Context, title, message string) error

// Action is what a watch does when its condition holds.
type Action interface {
	Validate(m Mapping) error
	Run(ctx context.Context, env ActionEnv, o Observation) error
}

// Kinds is every registry of the engine.
type Kinds struct {
	Views      *Registry[View]
	Controls   *Registry[Control]
	Refreshes  *Registry[Refresh]
	Conditions *Registry[Condition]
	Actions    *Registry[Action]
	// sizes are each view kind's sizes on Home (RegisterView).
	sizes map[string]Sizes
}

// RegisterView adds a view kind with the sizes it reads well at on Home and its default. Sizes a
// kind cannot have (none, a default not among them) are a programming error and panic, as a name
// registered twice does.
func (k *Kinds) RegisterView(kind string, build func(json.RawMessage) (View, error), sizes Sizes) {
	if err := sizes.validate(); err != nil {
		panic(fmt.Sprintf("widget: view %q: %v", kind, err))
	}
	k.Views.Register(kind, build)
	k.sizes[kind] = Sizes{Allowed: slices.Clone(sizes.Allowed), Default: sizes.Default}
}

// SizesOf is the sizes a view kind declared, false for a kind not registered.
func (k *Kinds) SizesOf(view string) (Sizes, bool) {
	s, ok := k.sizes[view]
	return Sizes{Allowed: slices.Clone(s.Allowed), Default: s.Default}, ok
}

// NewKinds is a set of empty registries.
func NewKinds() *Kinds {
	return &Kinds{
		Views:      NewRegistry[View]("view"),
		Controls:   NewRegistry[Control]("control"),
		Refreshes:  NewRegistry[Refresh]("refresh"),
		Conditions: NewRegistry[Condition]("condition"),
		Actions:    NewRegistry[Action]("action"),
		sizes:      map[string]Sizes{},
	}
}

// Builtin is the kinds nocturn ships: one line each. A new view, control, refresh, condition or
// action is a file with its configuration and its implementation, and a line here; a view's line
// says the sizes it reads well at on Home: a glance (a number, a time, a state) small or across a
// line, rows and curves across a line or taller.
func Builtin() *Kinds {
	k := NewKinds()

	glance := Sizes{Allowed: []Size{SizeSmall, SizeWide}, Default: SizeSmall}
	rows := Sizes{Allowed: []Size{SizeWide, SizeTall}, Default: SizeWide}
	k.RegisterView("stat", configOf(newStat), glance)
	k.RegisterView("list", configOf(newList), rows)
	k.RegisterView("countdown", configOf(newCountdown), glance)
	k.RegisterView("status", configOf(newStatus), glance)
	k.RegisterView("chart", configOf(newChart), rows)

	k.Controls.Register("segment", configOf(newSegment))
	k.Controls.Register("picker", configOf(newPicker))
	k.Controls.Register("drill", configOf(newDrill))
	k.Controls.Register("action", configOf(newActionKey))

	k.Refreshes.Register("interval", configOf(newInterval))
	k.Refreshes.Register("push", configOf(newPush))
	k.Refreshes.Register("before", configOf(newBefore))

	k.Conditions.Register("changed", configOf(newChanged))
	k.Conditions.Register("threshold", configOf(newThreshold))
	k.Conditions.Register("predicate", configOf(newPredicate))

	k.Actions.Register("notify", configOf(newNotify))
	k.Actions.Register("create_item", configOf(newCreateItem))
	k.Actions.Register("update_item", configOf(newUpdateItem))
	k.Actions.Register("append_history", configOf(newAppendHistory))
	return k
}
