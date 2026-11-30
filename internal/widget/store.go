package widget

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/efuturetoday/nocturn/internal/fsutil"
	"github.com/efuturetoday/nocturn/internal/permtree"
)

// StoreFile is where a workspace keeps its widgets and watches: beside permissions.json, outside the
// mount, so no file tool reaches what decides which calls run on their own.
const StoreFile = "widgets.json"

const storeVersion = 1

// Kind says whether a record is a widget or a watch.
type Kind string

// The two kinds of standing call.
const (
	KindWidget Kind = "widget"
	KindWatch  Kind = "watch"
)

// Status is where a widget or a watch stands.
type Status string

// The statuses.
const (
	// StatusPending: its request waits for the owner; it does not run.
	StatusPending Status = "pending"
	// StatusOK: it ran, and its last run worked.
	StatusOK Status = "ok"
	// StatusError: its last run failed; it runs again after a backoff.
	StatusError Status = "error"
	// StatusDenied: the permission tree refused a call; it runs again after a backoff, and the owner
	// may accept its request again.
	StatusDenied Status = "denied"
	// StatusPaused: a widget nobody looked at for a while; it runs again when a device looks.
	StatusPaused Status = "paused"
	// StatusIdle: its refresh has no time to run now (outside every window, before an item's lead).
	StatusIdle Status = "idle"
	// StatusEnded: a watch whose item is gone; it is removed.
	StatusEnded Status = "ended"
)

// State is what the engine keeps of a widget or a watch between runs.
type State struct {
	Status   Status    `json:"status"`
	Error    string    `json:"error,omitempty"`
	Failures int       `json:"failures,omitempty"`
	LastRun  time.Time `json:"lastRun,omitzero"`
	NextRun  time.Time `json:"nextRun,omitzero"`
	// Values are the last run's, Previous the run's before: a trend and a changed condition read both.
	Values   Values `json:"values,omitempty" tstype:"{ [key: string]: unknown }"`
	Previous Values `json:"previous,omitempty" tstype:"{ [key: string]: unknown }"`
	// Model is a widget's last rendered view.
	Model json.RawMessage `json:"model,omitempty" tstype:"unknown"`
	// Accepted is the hash of the request the owner accepted; a request that differs from it waits.
	Accepted string `json:"accepted,omitempty"`
	// Created and By say when and by whom it was made ("assistant" or "owner").
	Created time.Time `json:"created,omitzero"`
	By      string    `json:"by,omitempty"`
}

// Record is one widget or watch with its state, as stored.
type Record struct {
	Widget *Widget `json:"widget,omitempty"`
	Watch  *Watch  `json:"watch,omitempty"`
	State  State   `json:"state"`
}

// Kind is the record's kind.
func (r Record) Kind() Kind {
	if r.Watch != nil {
		return KindWatch
	}
	return KindWidget
}

// Spec is the record's shared half.
func (r Record) Spec() Spec {
	if r.Watch != nil {
		return r.Watch.Spec
	}
	if r.Widget != nil {
		return r.Widget.Spec
	}
	return Spec{}
}

type storeFile struct {
	Version int      `json:"version"`
	Records []Record `json:"records"`
	// Definitions are the definitions the owner accepted (ADR-40): a template's holder and the hash of
	// its Definition then. A file without them is one written before definitions were accepted once;
	// its widgets keep their own acceptances.
	Definitions map[permtree.Holder]string `json:"definitions,omitempty"`
	// Home is the widgets on Home in their order, each at its size (Engine.Home). A file without it
	// is one written before Home was arranged: its widgets stand in the order they were made.
	Home []Pin `json:"home,omitempty"`
}

// readStore reads the records, the accepted definitions and Home; a missing file is none, an
// unreadable one an error (nothing runs on a file nobody can read, and nothing is written over it).
func readStore(path string) (storeFile, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return storeFile{Version: storeVersion, Definitions: map[permtree.Holder]string{}}, nil
	}
	if err != nil {
		return storeFile{}, err
	}
	var f storeFile
	if err := json.Unmarshal(data, &f); err != nil {
		return storeFile{}, fmt.Errorf("%s: %w", path, err)
	}
	if f.Version != storeVersion {
		return storeFile{}, fmt.Errorf("%s: version %d, want %d", path, f.Version, storeVersion)
	}
	for _, r := range f.Records {
		if (r.Widget == nil) == (r.Watch == nil) {
			return storeFile{}, fmt.Errorf("%s: a record is a widget or a watch, one of them", path)
		}
	}
	for h := range f.Definitions {
		if err := h.Validate(); err != nil {
			return storeFile{}, fmt.Errorf("%s: definition: %w", path, err)
		}
	}
	if f.Definitions == nil {
		f.Definitions = map[permtree.Holder]string{}
	}
	return f, nil
}

// writeStore writes the records atomically, sorted by name, the accepted definitions and Home.
func writeStore(path string, recs []Record, defs map[permtree.Holder]string, home []Pin) error {
	recs = slices.Clone(recs)
	slices.SortFunc(recs, func(a, b Record) int { return strings.Compare(a.Spec().Name, b.Spec().Name) })
	data, err := json.MarshalIndent(storeFile{Version: storeVersion, Records: recs, Definitions: defs, Home: home}, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(path, append(data, '\n'), 0o600)
}
