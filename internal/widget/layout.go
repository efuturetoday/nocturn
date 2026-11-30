package widget

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
)

// Size is how much of Home a widget takes. It is abstract, never pixels: each surface draws it as it
// can (a phone and a desktop alike put two small ones on a line).
type Size string

// The sizes.
const (
	// SizeSmall is half a line: two stand side by side.
	SizeSmall Size = "small"
	// SizeWide is a whole line.
	SizeWide Size = "wide"
	// SizeTall is a whole line, taller: a list shows more rows, a chart more height.
	SizeTall Size = "tall"
)

// Sizes is what a view kind reads well at on Home, and the size a widget of it gets when nobody chose
// one. Every view kind declares it where it is registered (Kinds.RegisterView).
type Sizes struct {
	Allowed []Size
	Default Size
}

// Allows reports whether s is one of the sizes.
func (s Sizes) Allows(size Size) bool { return slices.Contains(s.Allowed, size) }

func (s Sizes) validate() error {
	if len(s.Allowed) == 0 || !s.Allows(s.Default) {
		return fmt.Errorf("sizes %v with default %q: want at least one, the default among them", s.Allowed, s.Default)
	}
	for _, a := range s.Allowed {
		if a != SizeSmall && a != SizeWide && a != SizeTall {
			return fmt.Errorf("size %q (want small, wide or tall)", a)
		}
	}
	return nil
}

// Pin is one widget on Home: which, and at what size. Home is a list of pins, in the order they
// stand; the store keeps it beside the widgets, so every device shows the same order.
//
// It is the first half of ADR-40's pins: a pin of step 4 is a block, a place, this order and size,
// and an end (until); Home's list becomes the pins of place "home".
type Pin struct {
	Widget string `json:"widget"`
	Size   Size   `json:"size"`
}

// Home is the widgets on Home in the order they stand, each at its size. Every widget has a pin: one
// made is put at the end at its view kind's default size (or the size it was made with), one deleted
// leaves. Until step 4 of ADR-40 draws a work item's widgets in the item, Home shows every widget,
// those of an item too.
func (e *Engine) Home() []Pin {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.home)
}

// ErrLayout is the refusal of an arrangement Home cannot take.
var ErrLayout = errors.New("not an arrangement of Home")

// Arrange puts the widgets on Home in the order of pins, each at its pin's size. Every pin must name
// a widget, at most once, at a size its view kind allows; a widget the pins leave out (one made
// meanwhile on another device) keeps its size and follows them, in the order it had. Nothing changes
// when one pin is refused.
func (e *Engine) Arrange(pins []Pin) error {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return ErrClosed
	}
	seen := map[string]bool{}
	var errs []error
	for _, p := range pins {
		en, ok := e.entries[p.Widget]
		switch {
		case !ok || en.rec.Widget == nil:
			errs = append(errs, fmt.Errorf("no widget %q", p.Widget))
		case seen[p.Widget]:
			errs = append(errs, fmt.Errorf("%q is named twice", p.Widget))
		default:
			if err := e.sizeFits(en, p.Size); err != nil {
				errs = append(errs, err)
			}
		}
		seen[p.Widget] = true
	}
	if err := errors.Join(errs...); err != nil {
		e.mu.Unlock()
		return fmt.Errorf("%w: %w", ErrLayout, err)
	}
	next := slices.Clone(pins)
	for _, p := range e.home {
		if !seen[p.Widget] {
			next = append(next, p)
		}
	}
	changed := !slices.Equal(next, e.home)
	e.home = next
	if changed {
		e.persist()
	}
	e.mu.Unlock()
	if changed {
		e.emit([]Event{{Layout: true}})
	}
	return nil
}

// SizeFor checks size against the view kind view: "" is the kind's default, any other a size the
// kind allows. It is what a tool checks before it makes a widget at a size.
func (k *Kinds) SizeFor(view string, size Size) (Size, error) {
	s, ok := k.sizes[view]
	if !ok {
		return "", fmt.Errorf("unknown view %q", view)
	}
	if size == "" {
		return s.Default, nil
	}
	if !s.Allows(size) {
		return "", fmt.Errorf("a %s is drawn %v, not %s", view, s.Allowed, size)
	}
	return size, nil
}

// sizeFits checks a size against the entry's view kind. Callers hold mu.
func (e *Engine) sizeFits(en *entry, size Size) error {
	name := en.rec.Spec().Name
	if size == "" {
		return fmt.Errorf("%q: no size given", name)
	}
	if _, err := e.cfg.Kinds.SizeFor(en.rec.Widget.View.Kind, size); err != nil {
		return fmt.Errorf("%q: %w", name, err)
	}
	return nil
}

// settle makes Home hold every widget once, in the order it had: a pin whose widget is gone leaves,
// a widget without one is put at the end (the oldest first) at want[name] or its kind's default, and
// a size its kind no longer allows (its view changed) becomes the default. It reports whether
// anything changed. Callers hold mu, or own e alone (New).
func (e *Engine) settle(want map[string]Size) bool {
	next := make([]Pin, 0, len(e.home))
	placed := map[string]bool{}
	for _, p := range e.home {
		en, ok := e.entries[p.Widget]
		if !ok || en.rec.Widget == nil || placed[p.Widget] {
			continue
		}
		placed[p.Widget] = true
		next = append(next, Pin{Widget: p.Widget, Size: e.fitted(en, p.Size)})
	}
	var fresh []*entry
	for name, en := range e.entries {
		if en.rec.Widget != nil && !placed[name] {
			fresh = append(fresh, en)
		}
	}
	slices.SortFunc(fresh, func(a, b *entry) int {
		return cmp.Or(a.rec.State.Created.Compare(b.rec.State.Created), cmp.Compare(a.rec.Spec().Name, b.rec.Spec().Name))
	})
	for _, en := range fresh {
		name := en.rec.Spec().Name
		next = append(next, Pin{Widget: name, Size: e.fitted(en, want[name])})
	}
	changed := !slices.Equal(next, e.home)
	e.home = next
	return changed
}

// fitted is size where the entry's view kind allows it, and the kind's default where not. A widget
// whose view kind is unknown (its record no longer builds) keeps what it had.
func (e *Engine) fitted(en *entry, size Size) Size {
	s, ok := e.cfg.Kinds.sizes[en.rec.Widget.View.Kind]
	switch {
	case !ok && size != "":
		return size
	case !ok:
		return SizeWide
	case s.Allows(size):
		return size
	}
	return s.Default
}
