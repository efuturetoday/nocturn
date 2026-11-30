package work

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// legacyReminder is a pending reminder as reminders.json kept it before reminders became items.
type legacyReminder struct {
	ID      string    `json:"id"`
	FireAt  time.Time `json:"fireAt"`
	Message string    `json:"message"`
	Title   string    `json:"title,omitempty"`
	ChatID  string    `json:"chatId,omitempty"`
}

// MigrateReminders carries the pending reminders of the file at legacy into the store, one open task
// for the owner each, with the reminder's time, its text as the body and the chat it was set in as
// the link; the file is then kept as legacy + ".migrated". A missing file is nothing to do, so a
// second run does nothing. It returns how many it carried.
func (s *Store) MigrateReminders(legacy string) (int, error) {
	data, err := os.ReadFile(legacy)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("work: %w", err)
	}
	var list []legacyReminder
	if err := json.Unmarshal(data, &list); err != nil {
		return 0, fmt.Errorf("work: %s: %w", legacy, err)
	}
	n := 0
	for _, r := range list {
		it := Item{
			Title: legacyTitle(r), Type: TypeTask, Status: StatusOpen, Assignee: Owner, By: Owner,
			Remind: &Reminder{At: r.FireAt},
		}
		if r.Title != "" || len(r.Message) > len(it.Title) {
			it.Body = r.Message
		}
		if r.ChatID != "" {
			it.Link = &Link{ID: r.ChatID}
		}
		if _, err := s.Create(it); err != nil {
			return n, err
		}
		n++
	}
	if err := os.Rename(legacy, legacy+".migrated"); err != nil {
		return n, fmt.Errorf("work: keeping %s: %w", legacy, err)
	}
	return n, nil
}

// legacyTitle is a reminder's title, or the first line of its message.
func legacyTitle(r legacyReminder) string {
	if t := strings.TrimSpace(r.Title); t != "" {
		return t
	}
	line, _, _ := strings.Cut(strings.TrimSpace(r.Message), "\n")
	if line == "" {
		return "Reminder"
	}
	return line
}
