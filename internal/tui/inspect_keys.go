package tui

import tui "github.com/grindlemire/go-tui"

// toggleInspect opens or closes the view. Opening moves no focus of its own: the modal traps it, and
// trapping means the framework pulls the keyboard onto the first station inside the overlay — which
// is the pane, the only focusable thing in there. Closing asks for the composer explicitly rather
// than trusting the modal's restore-by-index, because what is under the overlay may have changed
// while it was up.
func (a *app) toggleInspect() {
	open := !a.inspectOpen.Get()
	a.inspectOpen.Set(open)
	if open {
		a.openSection(sectionBoard)
		a.docFiles = -1 // force the first read
		a.refreshInspect()
		return
	}
	if !a.readOnly() {
		a.focusOn(a.composer)
	}
}

// openSection switches pages and starts the new one at the top with no filter. The filter belongs to
// the page it was typed on: carried across it would hide most of a list the reader never narrowed.
func (a *app) openSection(id sectionID) {
	a.inspectSection.Set(id)
	a.inspectFilter.Set("")
	a.inspectTyping.Set(false)
	a.inspectScroll.Set(0)
}

// inspectKeys drive the view. All preempt, for the reason the other overlays' keys do: a trapping
// modal ends its own KeyMap with a catch-all matching everything, and the preempt pass is the only
// one that runs before it.
//
// Digits rather than a cursor. A cursor over a two-column board would need its own h/j/k/l and would
// fight the pane for j and k; a digit is one keystroke from anywhere, and it is already this UI's
// idiom — the approval offers the same.
func (a *app) inspectKeys() tui.KeyMap {
	// While the filter is being typed it owns the keyboard, digits included: a page filtered to
	// "2fa" must not jump to section 2 halfway through the word.
	if a.inspectTyping.Get() {
		return tui.KeyMap{
			tui.OnPreemptStop(tui.KeyEscape, func(tui.KeyEvent) { a.clearFilter() }),
			tui.OnPreemptStop(tui.KeyEnter, func(tui.KeyEvent) { a.inspectTyping.Set(false) }),
			tui.OnPreemptStop(tui.KeyBackspace, func(tui.KeyEvent) { a.typeFilter(0, true) }),
			tui.OnPreemptStop(tui.AnyRune, func(ke tui.KeyEvent) { a.typeFilter(ke.Rune, false) }),
		}
	}
	km := tui.KeyMap{
		tui.OnPreemptStop(tui.KeyEscape, func(tui.KeyEvent) { a.escapeInspect() }),
		tui.OnPreemptStop(tui.Rune('k').Ctrl(), func(tui.KeyEvent) { a.toggleInspect() }),
	}
	if a.inspectSection.Get().Filterable() {
		km = append(km, tui.OnPreemptStop(tui.Rune('/'), func(tui.KeyEvent) { a.inspectTyping.Set(true) }))
	}
	for id := sectionAgents; id < sectionCount; id++ {
		km = append(km, tui.OnPreemptStop(tui.Rune(rune('0'+id)), func(tui.KeyEvent) { a.openSection(id) }))
	}
	return km
}

// escapeInspect peels one layer. Escape from a page goes back to the board rather than closing
// outright: opening the wrong section is the ordinary mistake, and it must cost one key. Ctrl+K is
// the way out from any depth.
func (a *app) escapeInspect() {
	if a.inspectSection.Get() == sectionBoard {
		a.toggleInspect()
		return
	}
	a.openSection(sectionBoard)
}

func (a *app) typeFilter(r rune, back bool) {
	q := a.inspectFilter.Get()
	if back {
		if runes := []rune(q); len(runes) > 0 {
			q = string(runes[:len(runes)-1])
		}
	} else {
		q += string(r)
	}
	a.inspectFilter.Set(q)
	a.inspectScroll.Set(0)
}

// clearFilter empties the filter and stops typing, but stays on the page — Escape here undoes the
// narrowing, not the navigation.
func (a *app) clearFilter() {
	a.inspectFilter.Set("")
	a.inspectTyping.Set(false)
	a.inspectScroll.Set(0)
}

// inspectTitle is the breadcrumb in the pane's border: where you are, and how you got there.
func (a *app) inspectTitle() string {
	if id := a.inspectSection.Get(); id != sectionBoard {
		return " workspace › " + id.Title() + " "
	}
	return " workspace "
}
