package widget

import (
	"errors"
	"fmt"
	"time"
)

// before runs only in the lead-up to a work item: every five minutes in the hour before the dentist,
// for the travel time there. Outside that it does not run, and after the item is due it stops.
type beforeConfig struct {
	// Lead is how long before the item is due it starts.
	Lead  string `json:"lead"`
	Every string `json:"every"`
}

type before struct {
	lead, every time.Duration
}

// maxLead bounds how long before an item a refresh may start.
const maxLead = 48 * time.Hour

func newBefore(c beforeConfig) (Refresh, error) {
	lead, err := time.ParseDuration(c.Lead)
	if err != nil || lead <= 0 || lead > maxLead {
		return nil, fmt.Errorf("lead %q must be a duration up to %s", c.Lead, maxLead)
	}
	every, err := parseEvery(c.Every)
	if err != nil {
		return nil, err
	}
	if every > lead {
		return nil, errors.New("every is longer than the lead: it would run once at most")
	}
	return before{lead: lead, every: every}, nil
}

func (b before) Every() time.Duration { return b.every }

// Next waits for the item on the clock: the one the widget or the watch belongs to.
func (b before) Next(c Clock, last, now time.Time) time.Time {
	if c.Items == nil || c.Item == "" {
		return time.Time{}
	}
	due, ok := c.Items.Due(c.Item)
	if !ok || !now.Before(due) {
		return time.Time{}
	}
	start := due.Add(-b.lead)
	next := now
	if !last.IsZero() {
		next = last.Add(b.every)
	}
	if next.Before(start) {
		next = start
	}
	if !next.Before(due) {
		return time.Time{}
	}
	return next
}
