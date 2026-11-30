package work

import (
	"slices"
	"time"
)

// Reminder is an item's time: when it pops, when it last did, and when the owner last read it
// popped. It is a part of its own beside the content and the workflow; the timers that pop it are
// timers.go's, the read state the inbox marks is MarkRead's.
type Reminder struct {
	// At is when it pops.
	At time.Time `json:"at"`
	// Popped is when it last popped; it pops again once At is moved past it (a snooze).
	Popped time.Time `json:"popped,omitzero"`
	// Read is when the owner last read it popped; it reads as unread while Popped is later.
	Read time.Time `json:"read,omitzero"`
}

// When is the item's time, zero for an item without one.
func (it Item) When() time.Time {
	if it.Remind == nil {
		return time.Time{}
	}
	return it.Remind.At
}

// SetWhen gives the item the time at, a snooze when it had one; zero takes its time away.
func (it *Item) SetWhen(at time.Time) {
	switch {
	case at.IsZero():
		it.Remind = nil
	case it.Remind == nil:
		it.Remind = &Reminder{At: at}
	default:
		r := *it.Remind
		r.At = at
		it.Remind = &r
	}
}

// PoppedAt is when the item last popped, zero when it never did.
func (it Item) PoppedAt() time.Time {
	if it.Remind == nil {
		return time.Time{}
	}
	return it.Remind.Popped
}

// Popped reports whether the item's time has come and it is still to be dealt with.
func (it Item) Popped() bool {
	return it.Remind != nil && !it.Remind.Popped.Before(it.Remind.At) && !it.Status.Closed()
}

// Due reports whether the item has a time it has not popped for yet.
func (it Item) Due() bool {
	return it.Remind != nil && it.Remind.Popped.Before(it.Remind.At) && !it.Status.Closed()
}

// Unread reports whether it popped after the owner last read it.
func (it Item) Unread() bool { return it.Popped() && it.Remind.Read.Before(it.Remind.Popped) }

// MarkRead marks the popped items with these ids read, every popped one when none is given, and
// reports how many changed.
func (s *Store) MarkRead(ids ...string) (int, error) {
	s.mu.Lock()
	now := time.Now()
	n := 0
	var err error
	for id, it := range s.items {
		if !it.Unread() || (len(ids) > 0 && !slices.Contains(ids, id)) {
			continue
		}
		r := *it.Remind
		r.Read = now
		it.Remind = &r
		s.items[id] = it
		n++
	}
	if n > 0 {
		err = s.save()
	}
	s.mu.Unlock()
	if n > 0 {
		s.changed()
	}
	return n, err
}
