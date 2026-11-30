package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/efuturetoday/nocturn/internal/widget"
	"github.com/efuturetoday/nocturn/internal/work"
)

// workItems is the widget engine's Items over the workspace's work items (ADR-32): a watch creates
// the item it then follows, sets its workflow status and fields, adds lines to its history, and ends
// when the item is gone or finished; a widget waits for an item's time. Nothing of the item is kept
// here; the work store is the one place items are.
type workItems struct{ store *work.Store }

var _ widget.Items = workItems{}

// Create makes the item, the owner's, open unless the action names a status.
func (w workItems) Create(_ context.Context, it widget.NewItem) (string, error) {
	status := work.StatusOpen
	if it.Status != "" {
		status = work.Status(it.Status)
	}
	if !status.Valid() {
		return "", fmt.Errorf("status %q is not a work item's (open, waiting, done …)", it.Status)
	}
	made, err := w.store.Create(work.Item{Type: it.Type, Title: it.Title, Body: it.Body, Status: status, Assignee: work.Owner, By: it.By})
	if err != nil {
		return "", err
	}
	return made.ID, nil
}

// Update sets the item's status and merges the fields into its content, which its type then
// validates as it does any change.
func (w workItems) Update(_ context.Context, id string, u widget.ItemUpdate) error {
	_, err := w.store.Update(id, u.By, func(it *work.Item) error {
		if u.Status != "" {
			s := work.Status(u.Status)
			if !s.Valid() {
				return fmt.Errorf("status %q is not a work item's (open, waiting, done …)", u.Status)
			}
			it.Status = s
		}
		if len(u.Fields) == 0 {
			return nil
		}
		data := map[string]any{}
		if len(it.Data) > 0 {
			if err := json.Unmarshal(it.Data, &data); err != nil {
				return errors.New("the item's content is not an object a watch can set fields of")
			}
		}
		for k, v := range u.Fields {
			data[k] = v
		}
		b, err := json.Marshal(data)
		if err != nil {
			return err
		}
		it.Data = b
		return nil
	})
	return err
}

// Append adds a line to the item's history.
func (w workItems) Append(_ context.Context, id, by, line string) error {
	return w.store.Note(id, by, line)
}

// Due is the item's time, when it has one.
func (w workItems) Due(id string) (time.Time, bool) {
	it, ok := w.store.Get(id)
	if !ok || it.When().IsZero() {
		return time.Time{}, false
	}
	return it.When(), true
}

// Exists reports whether the item is there and not finished: a watch ends with it.
func (w workItems) Exists(id string) bool {
	it, ok := w.store.Get(id)
	return ok && !it.Status.Closed()
}
