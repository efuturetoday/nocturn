package work

import "time"

// The store's timers: one per item with a moment to come, its reminder popping or a parked call
// expiring. They are a part of their own; the store arms them when an item is kept (put).

// Start arms a timer per item with a time to come — its reminder, a parked call's expiry — and
// calls fire when an item pops; one that is overdue pops at once. A draft nobody answered in time is
// dropped, and OnExpire told. Call once, when the workspace is wired.
func (s *Store) Start(fire func(Item)) {
	s.mu.Lock()
	s.fire = fire
	for _, it := range s.items {
		s.arm(it)
	}
	s.mu.Unlock()
}

// Stop disarms every timer; the items stay and are armed again by the next Start.
func (s *Store) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fire = nil
	for id, t := range s.timers {
		t.Stop()
		delete(s.timers, id)
	}
}

// arm sets the item's timer for its next moment, or none. Callers hold s.mu.
func (s *Store) arm(it Item) {
	if t, ok := s.timers[it.ID]; ok {
		t.Stop()
		delete(s.timers, it.ID)
	}
	if s.fire == nil {
		return
	}
	at, ok := next(it)
	if !ok {
		return
	}
	id := it.ID
	s.timers[id] = time.AfterFunc(max(time.Until(at), 0), func() { s.tick(id) })
}

// next is the item's next moment: when it pops, or when a waiting draft expires, the sooner.
func next(it Item) (time.Time, bool) {
	var at time.Time
	if it.Due() {
		at = it.Remind.At
	}
	if it.Call != nil && it.Status == StatusWaiting && !it.Call.Expires.IsZero() && (at.IsZero() || it.Call.Expires.Before(at)) {
		at = it.Call.Expires
	}
	return at, !at.IsZero()
}

// tick handles an item whose moment came: a draft past its time is dropped, an item due pops.
func (s *Store) tick(id string) {
	now := time.Now()
	var popped *Item
	expired := false
	it, err := s.Update(id, "", func(it *Item) error {
		if expire(it, now) {
			expired = true
			return nil
		}
		if it.Due() && !now.Before(it.Remind.At) {
			it.Remind.Popped = now
			cp := *it
			popped = &cp
		}
		return nil
	})
	if err != nil {
		s.log.Warn("work item timer", "id", id, "err", err)
		return
	}
	if expired {
		s.expired(it)
	}
	s.mu.Lock()
	fire := s.fire
	s.mu.Unlock()
	if popped != nil && fire != nil {
		fire(*popped)
	}
}
