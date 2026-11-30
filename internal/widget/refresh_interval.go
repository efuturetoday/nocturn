package widget

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// interval runs every so often, optionally only inside a daily time window (06:00 to 09:00 on
// weekdays for the train to work).
type intervalConfig struct {
	Every  string  `json:"every"`
	Window *window `json:"window,omitempty"`
}

type window struct {
	From string   `json:"from"`
	To   string   `json:"to"`
	Days []string `json:"days,omitempty"`
}

// MinEvery is the shortest interval any refresh may ask for.
const MinEvery = time.Minute

type interval struct {
	every    time.Duration
	from, to int // minutes after midnight; from == to == -1 is no window
	days     []time.Weekday
}

var weekdays = map[string]time.Weekday{
	"sun": time.Sunday, "mon": time.Monday, "tue": time.Tuesday, "wed": time.Wednesday,
	"thu": time.Thursday, "fri": time.Friday, "sat": time.Saturday,
}

func newInterval(c intervalConfig) (Refresh, error) {
	every, err := parseEvery(c.Every)
	if err != nil {
		return nil, err
	}
	r := interval{every: every, from: -1, to: -1}
	if c.Window == nil {
		return r, nil
	}
	if r.from, err = clockMinutes(c.Window.From); err != nil {
		return nil, fmt.Errorf("window from: %w", err)
	}
	if r.to, err = clockMinutes(c.Window.To); err != nil {
		return nil, fmt.Errorf("window to: %w", err)
	}
	if r.from == r.to {
		return nil, errors.New("a window from and to the same minute is empty")
	}
	for _, d := range c.Window.Days {
		wd, ok := weekdays[strings.ToLower(d)]
		if !ok {
			return nil, fmt.Errorf("day %q (want mon … sun)", d)
		}
		r.days = append(r.days, wd)
	}
	return r, nil
}

func parseEvery(s string) (time.Duration, error) {
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("every %q is not a duration such as 15m", s)
	}
	if d < MinEvery || d > 7*24*time.Hour {
		return 0, fmt.Errorf("every must be %s to a week", MinEvery)
	}
	return d, nil
}

func clockMinutes(s string) (int, error) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, fmt.Errorf("%q is not HH:MM", s)
	}
	return t.Hour()*60 + t.Minute(), nil
}

func (r interval) Every() time.Duration { return r.every }

func (r interval) Next(c Clock, last, now time.Time) time.Time {
	due := now
	if !last.IsZero() {
		due = last.Add(r.every)
	}
	if r.from < 0 {
		return due
	}
	return r.inWindow(due.In(locOf(c.Loc)))
}

// inWindow is t when it lies in a window, else the start of the next one.
func (r interval) inWindow(t time.Time) time.Time {
	for range 8 {
		day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
		if len(r.days) == 0 || slices.Contains(r.days, t.Weekday()) {
			start := day.Add(time.Duration(r.from) * time.Minute)
			end := day.Add(time.Duration(r.to) * time.Minute)
			if r.to < r.from {
				end = end.Add(24 * time.Hour) // a window over midnight
				if prevEnd := end.Add(-24 * time.Hour); t.Before(prevEnd) {
					return t // still inside yesterday's window
				}
			}
			switch {
			case t.Before(start):
				return start
			case t.Before(end):
				return t
			}
		}
		t = day.Add(24 * time.Hour)
	}
	return time.Time{}
}

func locOf(l *time.Location) *time.Location {
	if l == nil {
		return time.Local
	}
	return l
}
