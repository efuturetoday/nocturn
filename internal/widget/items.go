package widget

import (
	"context"
	"errors"
	"time"
)

// Items is the work items of ADR-32 as a widget and a watch reach them: a widget shown inside an item
// (its Spec.Item), a watch that follows one (creates it, updates its status, adds to its history) and
// ends with it. The workspace satisfies it over internal/work; NoItems stands in where there are no
// items, and every action on one says so.
type Items interface {
	// Create makes an item and returns its id.
	Create(ctx context.Context, it NewItem) (string, error)
	// Update changes an item's status and fields.
	Update(ctx context.Context, id string, u ItemUpdate) error
	// Append adds a line to an item's history, by the holder by.
	Append(ctx context.Context, id, by, line string) error
	// Due is when an item is due (its reminder time), if it has one.
	Due(id string) (time.Time, bool)
	// Exists reports whether an item is still there: a watch ends with its item.
	Exists(id string) bool
}

// NewItem is an item a watch creates.
type NewItem struct {
	// Type is the item's type ("task", "parcel" …); its layout is the work items'.
	Type   string `json:"type"`
	Title  string `json:"title"`
	Body   string `json:"body,omitempty"`
	Status string `json:"status,omitempty"`
	// By is the holder that made it: the watch (watch:<name>).
	By string `json:"by,omitempty"`
}

// ItemUpdate is what a watch changes on its item: its workflow status (one the items know, "done"),
// and fields of its content; By is the watch.
type ItemUpdate struct {
	By     string            `json:"by,omitempty"`
	Status string            `json:"status,omitempty"`
	Fields map[string]string `json:"fields,omitempty"`
}

// ErrNoItems is what every item action answers while no work items are wired.
var ErrNoItems = errors.New("work items are not available in this build")

// NoItems is Items with no items at all.
type NoItems struct{}

var _ Items = NoItems{}

// Create refuses.
func (NoItems) Create(context.Context, NewItem) (string, error) { return "", ErrNoItems }

// Update refuses.
func (NoItems) Update(context.Context, string, ItemUpdate) error { return ErrNoItems }

// Append refuses.
func (NoItems) Append(context.Context, string, string, string) error { return ErrNoItems }

// Due knows no item.
func (NoItems) Due(string) (time.Time, bool) { return time.Time{}, false }

// Exists reports true: with no items wired, a watch's link is kept rather than ended.
func (NoItems) Exists(string) bool { return true }
