package inbox

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

// Item is one thing the inbox shows: what every kind has, and the Detail only its kind has. A source
// hands out its items with its own ids; the Box's items carry the box's.
type Item struct {
	ID   string
	Kind string
	// At is when it happened; zero for what has no time of its own (a device waiting to join).
	At   time.Time
	Read bool
	// Waiting says it still needs an answer: it stays until it is answered and is never read.
	Waiting bool
	Title   string
	Message string
	// ChatID is the chat or agent run it came from, which opening it shows.
	ChatID string
	// Detail is what only this kind has, as its source shows it; nil when the kind has nothing more.
	Detail any
}

// Viewer is who looks at the inbox, as far as what a source shows depends on it.
type Viewer struct {
	// Enrol says the viewer may bring devices into the household; only such a viewer is shown the
	// devices asking to join.
	Enrol bool
}

// Source is one place inbox items come from, each with the source's own id.
type Source interface {
	Items(v Viewer) ([]Item, error)
}

// Marker is a source whose items have a read state. MarkRead marks the items with these ids of the
// source's own read, every one of them when none is given, and reports how many changed; an id it
// does not hold is not an error, as two devices marking one item is an ordinary race.
type Marker interface {
	MarkRead(ids ...string) (int, error)
}

// Box is one workspace's inbox: the sources registered with it, by name. Safe for concurrent use.
type Box struct {
	mu      sync.RWMutex
	names   []string
	sources map[string]Source
	changed func()
}

// NewBox is an inbox with no source yet.
func NewBox() *Box { return &Box{sources: map[string]Source{}} }

// idSep joins a source's name and the source's own id into an item's id in the box.
const idSep = ":"

// Add registers s under name, which becomes the prefix of its items' ids. Registering is wiring, done
// once when the box is composed: a name that is empty, holds the separator or is taken is a
// programming error and panics.
func (b *Box) Add(name string, s Source) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if name == "" || strings.Contains(name, idSep) {
		panic(fmt.Sprintf("inbox: source name %q", name))
	}
	if _, taken := b.sources[name]; taken {
		panic(fmt.Sprintf("inbox: source %q registered twice", name))
	}
	b.names = append(b.names, name)
	b.sources[name] = s
}

// OnChange sets the function called when what the box shows changed: an item arrived (Changed) or
// items were marked read.
func (b *Box) OnChange(fn func()) {
	b.mu.Lock()
	b.changed = fn
	b.mu.Unlock()
}

// Changed tells whoever watches the box that something arrived. A source whose items arrive on their
// own (the Log's OnAdd) is wired to it where the box is composed.
func (b *Box) Changed() {
	b.mu.RLock()
	fn := b.changed
	b.mu.RUnlock()
	if fn != nil {
		fn()
	}
}

// Items is the inbox for v: what waits above the rest, each part newest first.
func (b *Box) Items(v Viewer) ([]Item, error) {
	b.mu.RLock()
	names := slices.Clone(b.names)
	b.mu.RUnlock()
	return b.gather(v, names)
}

// ItemsOf is the items of the one source registered under name, ordered as Items orders them; none
// when nothing is registered under it.
func (b *Box) ItemsOf(v Viewer, name string) ([]Item, error) { return b.gather(v, []string{name}) }

func (b *Box) gather(v Viewer, names []string) ([]Item, error) {
	out := []Item{}
	for _, name := range names {
		s := b.source(name)
		if s == nil {
			continue
		}
		items, err := s.Items(v)
		if err != nil {
			return nil, fmt.Errorf("inbox %s: %w", name, err)
		}
		for _, it := range items {
			it.ID = name + idSep + it.ID
			out = append(out, it)
		}
	}
	slices.SortStableFunc(out, func(a, b Item) int {
		if a.Waiting != b.Waiting {
			if a.Waiting {
				return -1
			}
			return 1
		}
		return b.At.Compare(a.At)
	})
	return out, nil
}

// MarkRead marks the items with these ids read, each by the source its id names. An id that names
// no source, or a source without a read state (what waits), is ignored like an id a source does not
// hold.
func (b *Box) MarkRead(ids ...string) error {
	byName := map[string][]string{}
	var names []string
	for _, id := range ids {
		name, own, ok := strings.Cut(id, idSep)
		if !ok {
			continue
		}
		if _, seen := byName[name]; !seen {
			names = append(names, name)
		}
		byName[name] = append(byName[name], own)
	}
	return b.mark(names, func(name string) []string { return byName[name] })
}

// MarkAllRead marks every item of every source with a read state read.
func (b *Box) MarkAllRead() error {
	b.mu.RLock()
	names := slices.Clone(b.names)
	b.mu.RUnlock()
	return b.mark(names, func(string) []string { return nil })
}

// mark asks each named source that has a read state to mark its ids, and tells the watcher once when
// any of them changed.
func (b *Box) mark(names []string, ids func(name string) []string) error {
	changed := 0
	var errs []error
	for _, name := range names {
		m, ok := b.source(name).(Marker)
		if !ok {
			continue
		}
		n, err := m.MarkRead(ids(name)...)
		changed += n
		if err != nil {
			errs = append(errs, fmt.Errorf("inbox %s: %w", name, err))
		}
	}
	if changed > 0 {
		b.Changed()
	}
	return errors.Join(errs...)
}

func (b *Box) source(name string) Source {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.sources[name]
}

// Unread counts the items not read, waiting ones included: what a badge shows.
func Unread(items []Item) int {
	n := 0
	for _, it := range items {
		if !it.Read {
			n++
		}
	}
	return n
}
