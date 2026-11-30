package widget

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/permtree"
)

// Caller makes a tool call for a holder through the workspace's toolset and its permission tree.
// attended says a person set the call off (an action key) and may be asked; a refresh is never
// attended, and an Ask there must be refused rather than put to anyone.
type Caller interface {
	Call(ctx context.Context, h permtree.Holder, tool, args string, attended bool) (string, error)
}

// Pusher subscribes to a source's pushes: an MCP server's resource subscription. It reports false
// when the source cannot push (no such server, or one without subscriptions); changed may be called
// from any goroutine until ctx ends.
type Pusher interface {
	Subscribe(ctx context.Context, tool, resource string, changed func()) bool
}

// Limits bound what a workspace's widgets and watches may cost.
type Limits struct {
	// Widgets and Watches cap how many there may be (default 24 each).
	Widgets int
	Watches int
	// Idle pauses the widgets when no device has looked for that long (default 30 minutes; negative
	// never pauses). Watches never pause: nobody looks at them.
	Idle time.Duration
	// CallsPerHour caps the refresh calls of the whole workspace (default 600).
	CallsPerHour int
	// MaxBackoff caps how far a failing one's next run is pushed out (default 6 hours).
	MaxBackoff time.Duration
	// Watching is how long after a device last looked a widget that runs only while watched
	// (RunsWatched) still runs (default 5 minutes). It pauses after that, whatever Idle says.
	Watching time.Duration
}

func (l Limits) orDefaults() Limits {
	if l.Widgets <= 0 {
		l.Widgets = 24
	}
	if l.Watches <= 0 {
		l.Watches = 24
	}
	if l.Idle == 0 {
		l.Idle = 30 * time.Minute
	}
	if l.CallsPerHour <= 0 {
		l.CallsPerHour = 600
	}
	if l.MaxBackoff <= 0 {
		l.MaxBackoff = 6 * time.Hour
	}
	if l.Watching <= 0 {
		l.Watching = 5 * time.Minute
	}
	return l
}

// Event says that a widget or a watch changed. Removed: it is gone (deleted, or a watch whose item
// ended). Reset: its request changed, so what was accepted for it no longer counts. Layout: Home's
// order or sizes changed (Home); it names no record.
type Event struct {
	Kind    Kind
	Name    string
	Removed bool
	Reset   bool
	Layout  bool
}

// Config is what an engine is built over.
type Config struct {
	// Path is the store (StoreFile in the workspace's folder).
	Path   string
	Kinds  *Kinds
	Caller Caller
	// Items are the work items; nil is NoItems.
	Items Items
	// Notify is how a watch tells the household; nil leaves a notify action failing.
	Notify Notifier
	// Env is the household's places and time zone, asked when it is needed; nil is none and local
	// time.
	Env func() Env
	// Pusher is the hook for sources that push; nil is none, and push refreshes run on their
	// fallback interval.
	Pusher Pusher
	// Reach is what the calls reach beyond themselves, as the workspace reads it (the hosts a
	// plugin's code reaches for a call of its tool), in a form that is the same for the same reach;
	// it is hashed with the request, so a change of it waits for the owner again. nil is nothing.
	Reach func(calls []Call) []byte
	// ReadOnly reports whether a tool declares that it only reads (a built-in's spec, readOnly in
	// plugin.json, an MCP server's readOnlyHint). A source must: a refresh repeats its call with
	// nobody pressing anything. nil is no tool, so every source is refused. Action keys are a
	// person's press and may call any tool.
	ReadOnly func(tool string) bool
	// Definitions finds the definition of a plugin's template as the plugins are now (Template.
	// Definition); nil is none, and every widget runs on its own acceptance.
	Definitions func(plugin, id string) (Definition, bool)
	Limits      Limits
	Log         *slog.Logger
	// OnChange is told of every change, outside the engine's lock; it must not block.
	OnChange func(Event)
}

// runnable is a widget or a watch as the engine runs it. The engine has one loop for both — source,
// refresh, mapping — and what follows a run is the one thing they do differently.
type runnable interface {
	spec() Spec
	holder() permtree.Holder
	refresh() Refresh
	mapping() compiled
	controls() []Control
	// effects is what the owner accepts beyond the calls, as canonical JSON: a watch's condition,
	// actions and mapping; nothing for a widget, which only shows what it reads.
	effects() []byte
	// pausable: a widget pauses when nobody looks, a watch never.
	pausable() bool
	// after takes a run's frame into rec: a widget renders its view, a watch decides and acts.
	after(ctx context.Context, e *Engine, rec *Record, f Frame) error
}

// Engine runs a workspace's widgets and watches.
type Engine struct {
	cfg  Config
	wake chan struct{}
	wg   sync.WaitGroup

	mu      sync.Mutex
	closed  bool // Close was called: nothing is stored or changed any more
	entries map[string]*entry
	gens    uint64 // the last generation handed out; see entry.gen
	seen    time.Time
	calls   []time.Time // refresh calls within the last hour
	// defs are the accepted definitions: a template's holder and the hash of its Definition then.
	defs map[permtree.Holder]string
	// home is every widget on Home in its order, at its size (layout.go).
	home []Pin
}

type entry struct {
	rec Record
	run runnable // nil: the record no longer builds, and does not run
	// gen is the engine's, unique across every entry it ever held, and new whenever the spec changes:
	// a run that started before, or under an entry deleted and made again by the same name, is dropped.
	gen        uint64
	running    bool
	subscribed bool
	pushed     bool // a push arrived: due now
}

// New reads the store and builds every record. A record that no longer builds is kept, shown with
// why, and does not run; a store that cannot be read is an error.
func New(cfg Config) (*Engine, error) {
	if cfg.Kinds == nil || cfg.Caller == nil {
		return nil, errors.New("widget: an engine needs its kinds and a caller")
	}
	if cfg.Items == nil {
		cfg.Items = NoItems{}
	}
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}
	cfg.Limits = cfg.Limits.orDefaults()
	f, err := readStore(cfg.Path)
	if err != nil {
		return nil, fmt.Errorf("widget: %w", err)
	}
	e := &Engine{cfg: cfg, wake: make(chan struct{}, 1), entries: map[string]*entry{}, defs: f.Definitions, home: f.Home}
	for _, r := range f.Records {
		en := &entry{rec: r, gen: e.nextGen()}
		if run, err := e.build(r); err != nil {
			en.rec.State.Status, en.rec.State.Error = StatusError, "no longer valid: "+err.Error()
			cfg.Log.Warn("a widget or watch no longer builds; it does not run", "name", r.Spec().Name, "err", err)
		} else {
			en.run = run
		}
		e.entries[r.Spec().Name] = en
	}
	e.settle(nil)
	return e, nil
}

// Kinds is the registries the engine builds with: what a template is instantiated with.
func (e *Engine) Kinds() *Kinds { return e.cfg.Kinds }

func (e *Engine) env() Env {
	if e.cfg.Env == nil {
		return Env{Loc: time.Local}
	}
	env := e.cfg.Env()
	if env.Loc == nil {
		env.Loc = time.Local
	}
	return env
}

func (e *Engine) build(r Record) (runnable, error) {
	if r.Watch != nil {
		b, err := r.Watch.build(e.cfg.Kinds)
		return b, err
	}
	b, err := r.Widget.build(e.cfg.Kinds, e.env())
	return b, err
}

func (e *Engine) emit(evs []Event) {
	if e.cfg.OnChange == nil {
		return
	}
	for _, ev := range evs {
		e.cfg.OnChange(ev)
	}
}

// nextGen hands out a generation no entry has had. Callers hold mu, or own e alone (New).
func (e *Engine) nextGen() uint64 {
	e.gens++
	return e.gens
}

func (e *Engine) poke() {
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

// persist writes the store; callers hold mu. A failed write is logged: the engine keeps running on
// what it holds, and the next change writes again. A closed engine writes nothing: the folder may
// belong to an engine opened on it since.
func (e *Engine) persist() {
	if e.closed {
		return
	}
	recs := make([]Record, 0, len(e.entries))
	for _, en := range e.entries {
		recs = append(recs, en.rec)
	}
	if err := writeStore(e.cfg.Path, recs, e.defs, e.home); err != nil {
		e.cfg.Log.Error("widgets could not be stored", "err", err)
	}
}

// ── what a surface and a tool change ────────────────────────────────────────

// ErrExists is the refusal of a create whose name is taken.
var ErrExists = errors.New("a widget or a watch of that name exists")

// ErrNotFound is the refusal of a name nothing has.
var ErrNotFound = errors.New("no widget or watch of that name")

// ErrClosed is the refusal of a change after Close.
var ErrClosed = errors.New("the widgets are closed")

// Close ends the engine: from now on it stores nothing, refuses every change and starts no run. It
// does not wait for runs in flight; whoever ran Run waits for it to return first (it returns once
// its context ends and its runs have).
func (e *Engine) Close() {
	e.mu.Lock()
	e.closed = true
	e.mu.Unlock()
}

// PutWidget creates a widget, or replaces one when replace is set. Either way its own request waits
// for the owner again; one made from a template whose definition the owner accepted runs at once
// when it lies within it (Definition.Covers). by is who made it: "assistant" or "owner". A widget
// made stands at the end of Home at its view kind's default size; one replaced keeps its place, and
// its size where its view kind still allows it.
func (e *Engine) PutWidget(w Widget, by string, replace bool) (Record, error) {
	return e.PutWidgetAt(w, by, replace, "")
}

// PutWidgetAt is PutWidget with the size the widget stands at on Home: "" is its view kind's default
// for one made and its size now for one replaced; any other must be a size its view kind allows.
func (e *Engine) PutWidgetAt(w Widget, by string, replace bool, size Size) (Record, error) {
	if w.Params == nil {
		w.Params = map[string]string{}
	}
	b, err := w.build(e.cfg.Kinds, e.env())
	if err != nil {
		return Record{}, err
	}
	if err := e.readsOnly(w.Source); err != nil {
		return Record{}, fmt.Errorf("widget %q: %w", w.Name, err)
	}
	if at := standsIn(w.Item); !slices.Contains(w.Declared.Of(w.Item).Places, at) {
		return Record{}, fmt.Errorf("widget %q stands in %s, which its places %v do not name", w.Name, at, w.Declared.Of(w.Item).Places)
	}
	if err := offered(w.Params, b.ctrls, e.env()); err != nil {
		return Record{}, fmt.Errorf("widget %q: %w", w.Name, err)
	}
	if _, err := e.requestOf(b); err != nil {
		return Record{}, fmt.Errorf("widget %q: %w", w.Name, err)
	}
	if size != "" {
		if _, err := e.cfg.Kinds.SizeFor(w.View.Kind, size); err != nil {
			return Record{}, fmt.Errorf("widget %q: size: %w", w.Name, err)
		}
	}
	return e.put(Record{Widget: &w}, b, by, replace, size)
}

// PutWatch creates a watch, or replaces one when replace is set; its request waits for the owner.
func (e *Engine) PutWatch(w Watch, by string, replace bool) (Record, error) {
	if w.Params == nil {
		w.Params = map[string]string{}
	}
	b, err := w.build(e.cfg.Kinds)
	if err != nil {
		return Record{}, err
	}
	if err := e.readsOnly(w.Source); err != nil {
		return Record{}, fmt.Errorf("watch %q: %w", w.Name, err)
	}
	return e.put(Record{Watch: &w}, b, by, replace, "")
}

// readsOnly refuses a source whose tool does not declare that it only reads: a refresh repeats it
// with nobody pressing anything. An action key is a person's press and is not held to it.
func (e *Engine) readsOnly(src Source) error {
	if e.cfg.ReadOnly == nil || !e.cfg.ReadOnly(src.Tool) {
		return fmt.Errorf("source: %s is not declared read-only; a refresh repeats its call with nobody pressing anything, "+
			"so a source reads from a tool that only reads (an action key may call any tool)", src.Tool)
	}
	return nil
}

func (e *Engine) put(r Record, run runnable, by string, replace bool, size Size) (Record, error) {
	name := r.Spec().Name
	e.mu.Lock()
	old, exists := e.entries[name]
	switch {
	case e.closed:
		e.mu.Unlock()
		return Record{}, ErrClosed
	case exists && !replace:
		e.mu.Unlock()
		return Record{}, fmt.Errorf("%w: %q", ErrExists, name)
	case exists && old.rec.Kind() != r.Kind():
		e.mu.Unlock()
		return Record{}, fmt.Errorf("%q is a %s, not a %s", name, old.rec.Kind(), r.Kind())
	case !exists && replace:
		e.mu.Unlock()
		return Record{}, fmt.Errorf("%w: %q", ErrNotFound, name)
	case !exists && e.count(r.Kind()) >= e.limit(r.Kind()):
		e.mu.Unlock()
		return Record{}, fmt.Errorf("a workspace has at most %d %ss", e.limit(r.Kind()), r.Kind())
	}
	r.State = State{Status: StatusPending, Created: time.Now(), By: by}
	en := &entry{rec: r, run: run, gen: e.nextGen()}
	if exists {
		r.State.Created, r.State.By = old.rec.State.Created, old.rec.State.By
		en.rec.State = r.State
	}
	e.entries[name] = en
	laid := e.settle(map[string]Size{name: size})
	if i := slices.IndexFunc(e.home, func(p Pin) bool { return p.Widget == name }); i >= 0 && size != "" && e.home[i].Size != size {
		e.home[i].Size, laid = size, true
	}
	e.persist()
	e.mu.Unlock()
	evs := []Event{{Kind: r.Kind(), Name: name, Reset: exists}}
	if laid {
		evs = append(evs, Event{Layout: true})
	}
	e.emit(evs)
	e.poke()
	return r, nil
}

func (e *Engine) count(k Kind) int {
	n := 0
	for _, en := range e.entries {
		if en.rec.Kind() == k {
			n++
		}
	}
	return n
}

func (e *Engine) limit(k Kind) int {
	if k == KindWatch {
		return e.cfg.Limits.Watches
	}
	return e.cfg.Limits.Widgets
}

// Delete removes a widget or a watch and returns which it was.
func (e *Engine) Delete(name string) (Kind, error) {
	e.mu.Lock()
	en, ok := e.entries[name]
	switch {
	case e.closed:
		e.mu.Unlock()
		return "", ErrClosed
	case !ok:
		e.mu.Unlock()
		return "", fmt.Errorf("%w: %q", ErrNotFound, name)
	}
	delete(e.entries, name)
	laid := e.settle(nil)
	e.persist()
	e.mu.Unlock()
	evs := []Event{{Kind: en.rec.Kind(), Name: name, Removed: true}}
	if laid {
		evs = append(evs, Event{Layout: true})
	}
	e.emit(evs)
	return en.rec.Kind(), nil
}

// Get is one record.
func (e *Engine) Get(name string) (Record, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	en, ok := e.entries[name]
	if !ok {
		return Record{}, false
	}
	return e.view(en), true
}

// List is every record, sorted by name.
func (e *Engine) List() []Record {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]Record, 0, len(e.entries))
	for _, name := range slices.Sorted(maps.Keys(e.entries)) {
		out = append(out, e.view(e.entries[name]))
	}
	return out
}

// view is a record as it is shown: its status says pending while what it calls waits for the owner,
// and no longer once it is accepted (an accepted definition covering it), before its first run.
// Callers hold mu.
func (e *Engine) view(en *entry) Record {
	r := en.rec
	switch {
	case en.run != nil && !e.accepted(en):
		r.State.Status = StatusPending
	case en.run != nil && r.State.Status == StatusPending:
		r.State.Status = StatusIdle
	}
	return r
}

// Request is what the named widget or watch can call: its column's request.
func (e *Engine) Request(name string) (Request, error) {
	e.mu.Lock()
	en, ok := e.entries[name]
	e.mu.Unlock()
	if !ok {
		return Request{}, fmt.Errorf("%w: %q", ErrNotFound, name)
	}
	if en.run == nil {
		return Request{}, errors.New(en.rec.State.Error)
	}
	return e.requestOf(en.run)
}

func (e *Engine) requestOf(run runnable) (Request, error) {
	s := run.spec()
	return request(run.holder(), s.Source, s.Params, run.controls(), run.effects(), e.cfg.Reach, e.env())
}

// accepted reports whether the owner accepted what it calls as it is now: its own request, or the
// definition of the template it was made from, which it lies within. Callers hold mu.
func (e *Engine) accepted(en *entry) bool {
	if _, ok := e.covering(en); ok {
		return true
	}
	return e.ownAccepted(en)
}

// ownAccepted reports whether the owner accepted the entry's own request as it is now. Callers hold
// mu.
func (e *Engine) ownAccepted(en *entry) bool {
	if en.run == nil || en.rec.State.Accepted == "" {
		return false
	}
	r, err := e.requestOf(en.run)
	return err == nil && r.Hash == en.rec.State.Accepted
}

// covering is the accepted definition a widget made from a template lies within, if there is one: the
// template's definition as the plugin declares it now, accepted with that hash, covering every call
// the widget can make. Callers hold mu.
func (e *Engine) covering(en *entry) (Definition, bool) {
	w := en.rec.Widget
	if en.run == nil || w == nil || w.Template == nil || e.cfg.Definitions == nil {
		return Definition{}, false
	}
	d, ok := e.cfg.Definitions(w.Template.Plugin, w.Template.ID)
	if !ok || d.Hash == "" || e.defs[d.Holder] != d.Hash {
		return Definition{}, false
	}
	r, err := e.requestOf(en.run)
	if err != nil || !d.Covers(*w, r.Calls, en.run.refresh().Every(), e.env()) {
		return Definition{}, false
	}
	return d, true
}

// holderOf is the column the entry's calls are decided in: its definition's, while an accepted one
// covers it, and its own otherwise. Callers hold mu.
func (e *Engine) holderOf(en *entry) permtree.Holder {
	if d, ok := e.covering(en); ok {
		return d.Holder
	}
	return en.run.holder()
}

// Covering is the holder of the accepted definition the named widget runs under, "" when it runs
// on its own acceptance (or waits for one).
func (e *Engine) Covering(name string) permtree.Holder {
	e.mu.Lock()
	defer e.mu.Unlock()
	en, ok := e.entries[name]
	if !ok {
		return ""
	}
	if d, ok := e.covering(en); ok {
		return d.Holder
	}
	return ""
}

// DefinitionAccepted is the hash of the definition the owner accepted for holder, "" for none.
func (e *Engine) DefinitionAccepted(h permtree.Holder) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.defs[h]
}

// Definitions is every accepted definition's holder and hash.
func (e *Engine) Definitions() map[permtree.Holder]string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return maps.Clone(e.defs)
}

// AcceptDefinition records that the owner accepted d as it is (its hash): the workspace has written
// its column. Every widget made from its template that lies within it runs from now on, under its
// holder, with no question of its own.
func (e *Engine) AcceptDefinition(d Definition) error {
	if d.Hash == "" {
		return errors.New("a definition without a hash cannot be accepted")
	}
	return e.setDefinition(d.Holder, d.Hash)
}

// DropDefinition forgets the acceptance of holder's definition (its template changed or is gone):
// the widgets made from it run on their own acceptance again, or wait.
func (e *Engine) DropDefinition(h permtree.Holder) error { return e.setDefinition(h, "") }

func (e *Engine) setDefinition(h permtree.Holder, hash string) error {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return ErrClosed
	}
	if hash == "" {
		delete(e.defs, h)
	} else {
		e.defs[h] = hash
	}
	e.persist()
	var evs []Event
	for _, name := range slices.Sorted(maps.Keys(e.entries)) {
		if w := e.entries[name].rec.Widget; w != nil && w.Template != nil && TemplateHolder(w.Template.Plugin, w.Template.ID) == h {
			evs = append(evs, Event{Kind: KindWidget, Name: name})
		}
	}
	e.mu.Unlock()
	e.emit(evs)
	e.poke()
	return nil
}

// Accept records that the owner accepted the request whose hash is hash: the workspace has written
// its rules. A hash that is not the request's now (it changed in between) is refused.
func (e *Engine) Accept(name, hash string) error {
	r, err := e.Request(name)
	if err != nil {
		return err
	}
	if r.Hash != hash {
		return errors.New("the request changed since it was shown; look at it again")
	}
	e.mu.Lock()
	en, ok := e.entries[name]
	switch {
	case e.closed:
		e.mu.Unlock()
		return ErrClosed
	case !ok:
		e.mu.Unlock()
		return fmt.Errorf("%w: %q", ErrNotFound, name)
	}
	en.rec.State.Accepted = hash
	en.rec.State.Failures, en.rec.State.Error = 0, ""
	if en.rec.State.Status == StatusPending || en.rec.State.Status == StatusDenied {
		en.rec.State.Status = StatusIdle
	}
	e.persist()
	kind := en.rec.Kind()
	e.mu.Unlock()
	e.emit([]Event{{Kind: kind, Name: name}})
	e.poke()
	return nil
}

// Seen says a device looked at the widgets now: paused ones run again.
func (e *Engine) Seen() {
	e.mu.Lock()
	e.seen = time.Now()
	e.mu.Unlock()
	e.poke()
}

// RunNow makes the named one due at once (a person pulled to refresh).
func (e *Engine) RunNow(name string) error {
	e.mu.Lock()
	en, ok := e.entries[name]
	if ok {
		en.pushed = true
	}
	e.mu.Unlock()
	if !ok {
		return fmt.Errorf("%w: %q", ErrNotFound, name)
	}
	e.poke()
	return nil
}

// ── controls ────────────────────────────────────────────────────────────────

// ControlModel is one control as a surface shows it.
type ControlModel struct {
	Kind  string `json:"kind"`
	Model any    `json:"model" tstype:"unknown"`
}

// Controls is what the named widget's controls show now.
func (e *Engine) Controls(name string) []ControlModel {
	e.mu.Lock()
	en, ok := e.entries[name]
	if !ok || en.run == nil || en.rec.Widget == nil {
		e.mu.Unlock()
		return nil
	}
	params := maps.Clone(en.rec.Widget.Params)
	run, kinds := en.run, en.rec.Widget.Controls
	e.mu.Unlock()
	env := e.env()
	var out []ControlModel
	for i, c := range run.controls() {
		out = append(out, ControlModel{Kind: kinds[i].Kind, Model: c.Model(env, params)})
	}
	return out
}

// Use carries out one use of control index of the named widget, with the input a surface sent.
func (e *Engine) Use(ctx context.Context, name string, index int, input json.RawMessage) (any, error) {
	e.mu.Lock()
	en, ok := e.entries[name]
	if !ok || en.rec.Widget == nil {
		e.mu.Unlock()
		return nil, fmt.Errorf("%w: %q", ErrNotFound, name)
	}
	if en.run == nil {
		e.mu.Unlock()
		return nil, errors.New(en.rec.State.Error)
	}
	cs := en.run.controls()
	accepted := e.accepted(en)
	holder := e.holderOf(en)
	e.mu.Unlock()
	if index < 0 || index >= len(cs) {
		return nil, fmt.Errorf("widget %q has no control %d", name, index)
	}
	if !accepted {
		return nil, errors.New("this widget's request waits for the owner")
	}
	if len(input) == 0 {
		input = json.RawMessage("{}")
	}
	return cs[index].Use(ctx, use{e: e, name: name, holder: holder}, input)
}

// use is what a control may do with its widget: holder is the column its calls are decided in.
type use struct {
	e      *Engine
	name   string
	holder permtree.Holder
}

var _ Use = (*use)(nil)

func (u use) Env() Env { return u.e.env() }

func (u use) Params() map[string]string {
	u.e.mu.Lock()
	defer u.e.mu.Unlock()
	if en, ok := u.e.entries[u.name]; ok && en.rec.Widget != nil {
		return maps.Clone(en.rec.Widget.Params)
	}
	return nil
}

// SetParam sets a parameter to one of the values the controls offer for it, and runs the widget
// again with it. The values of the old parameter are dropped: a trend across two places is none.
func (u use) SetParam(name, value string) error {
	env := u.e.env()
	u.e.mu.Lock()
	en, ok := u.e.entries[u.name]
	switch {
	case u.e.closed:
		u.e.mu.Unlock()
		return ErrClosed
	case !ok || en.run == nil || en.rec.Widget == nil:
		u.e.mu.Unlock()
		return fmt.Errorf("%w: %q", ErrNotFound, u.name)
	}
	offered := false
	for _, c := range en.run.controls() {
		offered = offered || slices.Contains(c.Choices(env)[name], value)
	}
	if !offered {
		u.e.mu.Unlock()
		return fmt.Errorf("%q is not a value the widget offers for %s", value, name)
	}
	w := *en.rec.Widget
	w.Params = maps.Clone(w.Params)
	w.Params[name] = value
	b, err := w.build(u.e.cfg.Kinds, env)
	if err != nil {
		u.e.mu.Unlock()
		return err
	}
	en.rec.Widget, en.run = &w, b
	en.gen = u.e.nextGen()
	en.pushed = true
	en.rec.State.Values, en.rec.State.Previous = nil, nil
	u.e.persist()
	u.e.mu.Unlock()
	u.e.emit([]Event{{Kind: KindWidget, Name: u.name}})
	u.e.poke()
	return nil
}

// Call makes an action key's call: the widget's, for the person who pressed it.
func (u use) Call(ctx context.Context, src Source) (string, error) {
	args, err := src.With(u.Params())
	if err != nil {
		return "", err
	}
	return u.e.cfg.Caller.Call(ctx, u.holder, src.Tool, args, true)
}

// Render draws the widget's current values as another view (a drill-in's detail).
func (u use) Render(v Variant) (any, error) {
	view, err := u.e.cfg.Kinds.Views.Build(v)
	if err != nil {
		return nil, err
	}
	u.e.mu.Lock()
	en, ok := u.e.entries[u.name]
	if !ok || en.rec.Widget == nil {
		u.e.mu.Unlock()
		return nil, fmt.Errorf("%w: %q", ErrNotFound, u.name)
	}
	m := en.rec.Widget.Map
	st := en.rec.State
	u.e.mu.Unlock()
	if err := view.Validate(m); err != nil {
		return nil, err
	}
	return view.Render(Frame{Values: st.Values, Previous: st.Previous, HasPrevious: st.Previous != nil,
		Now: time.Now(), Loc: u.e.env().Loc})
}

// ── the loop ────────────────────────────────────────────────────────────────

// Run runs every widget and watch when it is due until ctx ends, then waits for the runs it started.
// It sleeps until the earliest one is due, or until something changes; it does not poll.
func (e *Engine) Run(ctx context.Context) {
	defer e.wg.Wait()
	for {
		now := time.Now()
		next := e.dispatch(ctx, now)
		var timer *time.Timer
		var fire <-chan time.Time
		if !next.IsZero() {
			timer = time.NewTimer(max(next.Sub(now), 0))
			fire = timer.C
		}
		select {
		case <-ctx.Done():
			if timer != nil {
				timer.Stop()
			}
			return
		case <-fire:
		case <-e.wake:
			if timer != nil {
				timer.Stop()
			}
		}
	}
}

// dispatch starts every run that is due at now and returns when the next one is.
func (e *Engine) dispatch(ctx context.Context, now time.Time) time.Time {
	env := e.env()
	var evs []Event
	var next time.Time
	soonest := func(t time.Time) {
		if !t.IsZero() && (next.IsZero() || t.Before(next)) {
			next = t
		}
	}
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return time.Time{}
	}
	idle := e.cfg.Limits.Idle > 0 && (e.seen.IsZero() || now.Sub(e.seen) > e.cfg.Limits.Idle)
	unwatched := e.seen.IsZero() || now.Sub(e.seen) > e.cfg.Limits.Watching
	for _, name := range slices.Sorted(maps.Keys(e.entries)) {
		en := e.entries[name]
		if en.run == nil || en.running {
			continue
		}
		st := &en.rec.State
		was := st.Status
		switch {
		case !e.accepted(en):
			st.Status = StatusPending
		case en.run.pausable() && (idle || unwatched && en.rec.Widget.Declared.Of(en.rec.Widget.Item).Runs == RunsWatched):
			st.Status = StatusPaused
		default:
			e.subscribe(ctx, name, en)
			due := e.due(en, env, now)
			st.NextRun = due
			switch {
			case due.IsZero():
				if st.Status != StatusError && st.Status != StatusDenied {
					st.Status = StatusIdle
				}
			case due.After(now):
				soonest(due)
				if st.Status == StatusPaused || st.Status == StatusPending {
					st.Status = StatusIdle
				}
			case !e.takeCall(now):
				soonest(e.calls[0].Add(time.Hour))
			default:
				en.running, en.pushed = true, false
				e.wg.Add(1)
				go e.runOne(ctx, name, en.gen)
			}
		}
		if st.Status != was {
			evs = append(evs, Event{Kind: en.rec.Kind(), Name: name})
		}
	}
	e.mu.Unlock()
	e.emit(evs)
	return next
}

// due is when an entry runs next: its refresh's time, at once after a push, and no sooner than its
// backoff allows after a failure. Callers hold mu.
func (e *Engine) due(en *entry, env Env, now time.Time) time.Time {
	st := en.rec.State
	r := en.run.refresh()
	if en.pushed {
		return now
	}
	at := r.Next(Clock{Loc: env.Loc, Items: e.cfg.Items, Item: en.run.spec().Item}, st.LastRun, now)
	if at.IsZero() || st.Failures == 0 || st.LastRun.IsZero() {
		return at
	}
	backoff := r.Every()
	for i := 1; i < st.Failures && backoff < e.cfg.Limits.MaxBackoff; i++ {
		backoff *= 2
	}
	if back := st.LastRun.Add(min(backoff, e.cfg.Limits.MaxBackoff)); back.After(at) {
		return back
	}
	return at
}

// takeCall counts a refresh call against the hourly quota, refusing when it is spent. Callers hold
// mu.
func (e *Engine) takeCall(now time.Time) bool {
	e.calls = slices.DeleteFunc(e.calls, func(t time.Time) bool { return now.Sub(t) >= time.Hour })
	if len(e.calls) >= e.cfg.Limits.CallsPerHour {
		return false
	}
	e.calls = append(e.calls, now)
	return true
}

// subscribe asks the pusher, once, to tell the engine when a pushed source changes. Callers hold mu.
func (e *Engine) subscribe(ctx context.Context, name string, en *entry) {
	p, ok := en.run.refresh().(Pushed)
	if !ok || e.cfg.Pusher == nil || en.subscribed {
		return
	}
	en.subscribed = true
	gen := en.gen
	tool := en.run.spec().Source.Tool
	go func() {
		ok := e.cfg.Pusher.Subscribe(ctx, tool, p.Resource(), func() {
			e.mu.Lock()
			if cur, ok := e.entries[name]; ok && cur.gen == gen {
				cur.pushed = true
			}
			e.mu.Unlock()
			e.poke()
		})
		if !ok {
			e.cfg.Log.Info("the source cannot push; the widget refreshes on its interval", "name", name, "tool", tool)
		}
	}()
}

// runOne makes one run of the named entry and takes its result in, unless the spec changed while it
// ran (gen), in which case the result is dropped and the new spec runs.
func (e *Engine) runOne(ctx context.Context, name string, gen uint64) {
	defer e.wg.Done()
	e.mu.Lock()
	en, ok := e.entries[name]
	if !ok || en.gen != gen {
		if ok {
			en.running = false
		}
		e.mu.Unlock()
		return
	}
	rec := copyRecord(en.rec)
	run := en.run
	holder := e.holderOf(en)
	e.mu.Unlock()

	spec := run.spec()
	if rec.Watch != nil && spec.Item != "" && !e.cfg.Items.Exists(spec.Item) {
		e.end(name, gen)
		return
	}
	values, err := e.observe(ctx, run, spec, holder)
	now := time.Now()
	st := &rec.State
	st.LastRun = now
	if err == nil {
		f := Frame{Values: values, Previous: st.Values, HasPrevious: st.Values != nil, Now: now, Loc: e.env().Loc}
		st.Previous, st.Values = st.Values, values
		err = run.after(ctx, e, &rec, f)
	}
	switch {
	case err == nil:
		st.Status, st.Error, st.Failures = StatusOK, "", 0
	case errors.Is(err, gate.ErrDenied):
		st.Status, st.Error = StatusDenied, err.Error()
		st.Failures++
	default:
		st.Status, st.Error = StatusError, err.Error()
		st.Failures++
	}
	if err != nil {
		e.cfg.Log.Warn("a widget or watch run failed", "name", name, "failures", st.Failures, "err", err)
	}

	e.mu.Lock()
	en, ok = e.entries[name]
	if !ok || en.gen != gen {
		if ok {
			en.running = false
		}
		e.mu.Unlock()
		e.poke()
		return
	}
	rec.State.Accepted = en.rec.State.Accepted // accepted meanwhile counts
	if rec.Watch != nil && rec.Watch.Item != en.rec.Watch.Item {
		// An action linked the watch to the item it created: it follows that one from now on.
		if b, err := rec.Watch.build(e.cfg.Kinds); err == nil {
			en.run = b
		}
	}
	en.rec, en.running = rec, false
	e.persist()
	e.mu.Unlock()
	e.emit([]Event{{Kind: rec.Kind(), Name: name}})
	e.poke()
}

// observe makes the call and reads its values. A parameter whose value its controls no longer offer
// (the household removed that place) is refused before the call: the request names only what they
// offer, so the call would be one nobody accepted.
func (e *Engine) observe(ctx context.Context, run runnable, spec Spec, holder permtree.Holder) (Values, error) {
	if err := e.readsOnly(spec.Source); err != nil {
		return nil, err
	}
	if err := offered(spec.Params, run.controls(), e.env()); err != nil {
		return nil, err
	}
	args, err := spec.Source.With(spec.Params)
	if err != nil {
		return nil, err
	}
	out, err := e.cfg.Caller.Call(ctx, holder, spec.Source.Tool, args, false)
	if err != nil {
		return nil, err
	}
	answer, err := ParseAnswer(out)
	if err != nil {
		return nil, err
	}
	return run.mapping().apply(answer, e.env().Loc)
}

// end removes a watch whose item is gone.
func (e *Engine) end(name string, gen uint64) {
	e.mu.Lock()
	en, ok := e.entries[name]
	if !ok || en.gen != gen {
		if ok {
			en.running = false
		}
		e.mu.Unlock()
		return
	}
	delete(e.entries, name)
	e.persist()
	e.mu.Unlock()
	e.cfg.Log.Info("a watch ended with its item", "watch", name)
	e.emit([]Event{{Kind: KindWatch, Name: name, Removed: true}})
}

func copyRecord(r Record) Record {
	if r.Widget != nil {
		w := *r.Widget
		r.Widget = &w
	}
	if r.Watch != nil {
		w := *r.Watch
		r.Watch = &w
	}
	return r
}

// ── the two runnables ───────────────────────────────────────────────────────

func (b builtWidget) spec() Spec              { return b.def.Spec }
func (b builtWidget) holder() permtree.Holder { return b.def.Holder() }
func (b builtWidget) refresh() Refresh        { return b.every }
func (b builtWidget) mapping() compiled       { return b.values }
func (b builtWidget) controls() []Control     { return b.ctrls }
func (b builtWidget) effects() []byte         { return nil }
func (b builtWidget) pausable() bool          { return true }

// after renders the view.
func (b builtWidget) after(_ context.Context, _ *Engine, rec *Record, f Frame) error {
	m, err := b.view.Render(f)
	if err != nil {
		return err
	}
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	rec.State.Model = data
	return nil
}

func (b builtWatch) spec() Spec              { return b.def.Spec }
func (b builtWatch) holder() permtree.Holder { return b.def.Holder() }
func (b builtWatch) refresh() Refresh        { return b.every }
func (b builtWatch) mapping() compiled       { return b.values }
func (b builtWatch) controls() []Control     { return nil }
func (b builtWatch) effects() []byte         { return b.accepts }
func (b builtWatch) pausable() bool          { return false }

// after decides and acts: every action runs when the condition holds, and the first failure is the
// run's.
func (b builtWatch) after(ctx context.Context, e *Engine, rec *Record, f Frame) error {
	if !b.when.Holds(f) {
		return nil
	}
	env := ActionEnv{
		Watch: rec.Watch.Name, Title: rec.Watch.Title, Item: rec.Watch.Item,
		Items: e.cfg.Items, Notify: e.cfg.Notify,
		Link: func(id string) { rec.Watch.Item = id },
	}
	var errs []error
	for _, a := range b.then {
		if err := a.Run(ctx, env, f); err != nil {
			errs = append(errs, err)
		}
		env.Item = rec.Watch.Item
	}
	return errors.Join(errs...)
}
