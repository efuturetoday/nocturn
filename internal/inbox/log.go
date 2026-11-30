package inbox

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/efuturetoday/nocturn/internal/fsutil"
)

// Limit is how many entries a log keeps; the oldest go first.
const Limit = 200

// Entry is one thing a producer had kept: its kind (the producer's name for it), when, whether it
// was read, the chat or run it came from, a title and a message when it has them, and the producer's
// own Data, which the log stores and never reads.
type Entry struct {
	ID      string          `json:"id"`
	Kind    string          `json:"kind"`
	At      time.Time       `json:"at"`
	Read    bool            `json:"read,omitempty"`
	ChatID  string          `json:"chatId,omitempty"`
	Title   string          `json:"title,omitempty"`
	Message string          `json:"message,omitempty"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// Log is one workspace's kept entries, in inbox.json beside permissions.json (outside the mount, so
// no file tool reaches it). Safe for concurrent use.
type Log struct {
	path string

	mu      sync.Mutex
	entries []Entry // newest first
	added   func()
}

type file struct {
	Version int     `json:"version"`
	Entries []Entry `json:"entries"`
}

const version = 1

// New is a log that is kept in memory only: what a workspace uses when its inbox.json cannot be read
// and must not be written over.
func New() *Log { return &Log{} }

// Open reads the log at path; a missing file is an empty log. A file it cannot read is an error, so
// a corrupt log is not silently written over.
func Open(path string) (*Log, error) {
	l := &Log{path: path}
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return l, nil
	case err != nil:
		return nil, err
	}
	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("inbox %s: %w", path, err)
	}
	if f.Version != version {
		return nil, fmt.Errorf("inbox %s: version %d, this build reads %d", path, f.Version, version)
	}
	l.entries = f.Entries
	return l, nil
}

// OnAdd sets the function called after an entry was added, outside the log's lock.
func (l *Log) OnAdd(fn func()) {
	l.mu.Lock()
	l.added = fn
	l.mu.Unlock()
}

// Add records e at the front, giving it an id and the time when it has none, and returns it. A log
// that cannot be written is still kept in memory: the entry is there until a restart, and the error
// says the rest.
func (l *Log) Add(e Entry) (Entry, error) {
	if e.ID == "" {
		e.ID = newID()
	}
	if e.At.IsZero() {
		e.At = time.Now()
	}
	l.mu.Lock()
	l.entries = slices.Insert(l.entries, 0, e)
	slices.SortStableFunc(l.entries, func(a, b Entry) int { return cmp.Compare(b.At.UnixNano(), a.At.UnixNano()) })
	if len(l.entries) > Limit {
		l.entries = l.entries[:Limit]
	}
	err := l.save()
	fn := l.added
	l.mu.Unlock()
	if fn != nil {
		fn()
	}
	return e, err
}

// List is every entry of kind, newest first.
func (l *Log) List(kind string) []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []Entry
	for _, e := range l.entries {
		if e.Kind == kind {
			out = append(out, e)
		}
	}
	return out
}

// MarkRead marks the entries of kind with these ids read, and every one of kind when no id is given,
// reporting how many changed. An id it does not hold is not an error: two devices marking the same
// entry is an ordinary race.
func (l *Log) MarkRead(kind string, ids ...string) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for i := range l.entries {
		e := &l.entries[i]
		if e.Kind == kind && !e.Read && (len(ids) == 0 || slices.Contains(ids, e.ID)) {
			e.Read = true
			n++
		}
	}
	if n == 0 {
		return 0, nil
	}
	return n, l.save()
}

// save writes the log. Callers hold mu.
func (l *Log) save() error {
	if l.path == "" {
		return nil
	}
	data, err := json.MarshalIndent(file{Version: version, Entries: l.entries}, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(l.path, append(data, '\n'), 0o600)
}

func newID() string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		panic("inbox: crypto/rand failed: " + err.Error())
	}
	return hex.EncodeToString(b)
}
