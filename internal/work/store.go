package work

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/efuturetoday/nocturn/internal/fsutil"
)

// version is the layout of the file. A file of another version is refused rather than guessed at.
const version = 1

// file is the store on disk.
type file struct {
	Version     int          `json:"version"`
	Collections []Collection `json:"collections"`
	Items       []Item       `json:"items"`
}

// Errors a caller can tell apart.
var (
	// ErrNotFound is an id the store does not hold.
	ErrNotFound = errors.New("work: no such item")
	// ErrNotWaiting is an answer to a draft that is not waiting for one (answered already, dropped,
	// or not a draft).
	ErrNotWaiting = errors.New("work: the item is not a draft waiting for an answer")
	// ErrExpired is an answer to a draft whose time ran out before it came: it is dropped, as its
	// timer would have dropped it.
	ErrExpired = errors.New("work: the draft expired before it was answered")
	// ErrNoCollection is a collection the store does not hold.
	ErrNoCollection = errors.New("work: no such collection")
)

// Store is a workspace's work items, kept in one file. Safe for concurrent use.
type Store struct {
	path  string
	types Types
	log   *slog.Logger

	mu          sync.Mutex
	items       map[string]Item
	collections map[string]Collection
	timers      map[string]*time.Timer
	revs        *revisions
	fire        func(Item)
	onChange    func()
	onExpire    func(Item)
	// claimed are the drafts this process claimed (Claim) and has not settled: in progress with a
	// live claim. Kept by put.
	claimed map[string]bool
}

// New is a store of items of types, kept in memory only: what a workspace runs on when its file
// cannot be read, so that file is not written over.
func New(types Types) *Store {
	return &Store{
		types: types, log: slog.New(slog.DiscardHandler),
		items: map[string]Item{}, collections: map[string]Collection{}, timers: map[string]*time.Timer{}, claimed: map[string]bool{},
		revs: &revisions{mem: map[string][]Revision{}},
	}
}

// Open reads the store of items of types at path, their revisions in the folder beside it; a missing
// file is an empty store. A file that cannot be read or is of another version is an error, and nothing
// is written over it.
func Open(path string, types Types) (*Store, error) {
	s := New(types)
	s.path = path
	s.revs = &revisions{dir: filepath.Join(filepath.Dir(path), revisionsDir)}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("work: %w", err)
	}
	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("work: %s: %w", path, err)
	}
	if f.Version != version {
		return nil, fmt.Errorf("work: %s is version %d, this build reads %d", path, f.Version, version)
	}
	for _, it := range f.Items {
		s.items[it.ID] = it
	}
	for _, c := range f.Collections {
		s.collections[c.ID] = c
	}
	return s, nil
}

// Types is the registry the store checks items against.
func (s *Store) Types() Types { return s.types }

// SetLogger attaches a logger; nil is ignored.
func (s *Store) SetLogger(l *slog.Logger) {
	if l != nil {
		s.log = l
	}
}

// OnChange sets the function called after the items changed. It runs outside the store's lock.
func (s *Store) OnChange(fn func()) {
	s.mu.Lock()
	s.onChange = fn
	s.mu.Unlock()
}

func (s *Store) changed() {
	s.mu.Lock()
	fn := s.onChange
	s.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// List is every item, newest first.
func (s *Store) List() []Item {
	s.mu.Lock()
	out := make([]Item, 0, len(s.items))
	for _, it := range s.items {
		out = append(out, it)
	}
	s.mu.Unlock()
	slices.SortFunc(out, func(a, b Item) int { return cmp.Or(b.Created.Compare(a.Created), cmp.Compare(a.ID, b.ID)) })
	return out
}

// Get is the item with id.
func (s *Store) Get(id string) (Item, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	it, ok := s.items[id]
	return it, ok
}

// Refs is every attachment ref an item or one of its kept revisions holds, for the attachment store's
// sweep. Revisions that cannot be read are an error: the sweep then spares everything.
func (s *Store) Refs() (map[string]bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out, err := s.revs.refs()
	if err != nil {
		return nil, err
	}
	for _, it := range s.items {
		for _, r := range it.Refs() {
			out[r] = true
		}
	}
	return out, nil
}

// Create keeps it as a new item: it gets an id and its times, and a first history line for its
// status. Its type, data, status and assignee must be valid.
func (s *Store) Create(it Item) (Item, error) {
	now := time.Now()
	it.ID = newID()
	it.Created, it.Updated = now, now
	it.History = []Change{{At: now, Status: it.Status, By: it.By}}
	s.mu.Lock()
	err := s.checkItem(it)
	if err == nil {
		err = s.put(it)
	}
	s.mu.Unlock()
	if err != nil {
		return Item{}, err
	}
	s.changed()
	return it, nil
}

// Update changes the item with id by fn, which edits a copy; by is who changes it, recorded with a
// status it moves to and with a revision when its content changed (the note of a history line fn
// added is the revision's). It is the one way an item changes. An error from fn changes nothing and
// is returned.
func (s *Store) Update(id, by string, fn func(*Item) error) (Item, error) {
	s.mu.Lock()
	it, ok := s.items[id]
	if !ok {
		s.mu.Unlock()
		return Item{}, ErrNotFound
	}
	next := it
	next.Attachments = slices.Clone(it.Attachments)
	next.History = slices.Clone(it.History)
	if it.Call != nil {
		c := *it.Call
		next.Call = &c
	}
	if it.Remind != nil {
		r := *it.Remind
		next.Remind = &r
	}
	if err := fn(&next); err != nil {
		s.mu.Unlock()
		return Item{}, err
	}
	now := time.Now()
	next.ID, next.Created, next.Updated = it.ID, it.Created, now
	if next.Status != it.Status {
		// A note fn added with the change is the change's own line.
		if n := len(next.History); n > len(it.History) && next.History[n-1].Status == "" {
			next.History[n-1].Status = next.Status
			next.History[n-1].By = cmp.Or(next.History[n-1].By, by)
		} else {
			next.History = append(next.History, Change{At: now, Status: next.Status, By: by})
		}
	}
	if err := s.checkItem(next); err != nil {
		s.mu.Unlock()
		return Item{}, err
	}
	undo, err := s.revise(it, next, by, now)
	if err != nil {
		s.mu.Unlock()
		return Item{}, err
	}
	if err = s.put(next); err != nil {
		undo()
	}
	s.mu.Unlock()
	if err != nil {
		return Item{}, err
	}
	s.changed()
	return next, nil
}

// Note adds a line to the item's history without changing anything else.
func (s *Store) Note(id, by, note string) error {
	_, err := s.Update(id, by, func(it *Item) error {
		it.History = append(it.History, Change{At: time.Now(), By: by, Note: note})
		return nil
	})
	return err
}

// Claim moves a draft that waits for an answer to in-progress, so a second answer from another
// device finds it taken (ErrNotWaiting). A draft whose time ran out (after the daemon was down, before
// its timer fired) is dropped instead, OnExpire is told, and the answer is refused with ErrExpired.
func (s *Store) Claim(id, by string, a Action) (Item, error) {
	expired := false
	it, err := s.Update(id, by, func(it *Item) error {
		if !it.AwaitsAnswer() {
			return ErrNotWaiting
		}
		if expire(it, time.Now()) {
			expired = true
			return nil
		}
		it.Status = StatusInProgress
		it.Call.Answer = a
		s.claimed[it.ID] = true // Update holds s.mu while fn runs
		return nil
	})
	if err != nil {
		return Item{}, err
	}
	if expired {
		s.expired(it)
		return Item{}, ErrExpired
	}
	return it, nil
}

// OnExpire sets the function told of a draft dropped because nobody answered it in time, by its
// timer or by an answer that came too late. It runs outside the store's lock.
func (s *Store) OnExpire(fn func(Item)) {
	s.mu.Lock()
	s.onExpire = fn
	s.mu.Unlock()
}

func (s *Store) expired(it Item) {
	s.log.Info("parked draft expired", "id", it.ID)
	s.mu.Lock()
	fn := s.onExpire
	s.mu.Unlock()
	if fn != nil {
		fn(it)
	}
}

// expire drops a draft waiting past its time; it reports whether it did.
func expire(it *Item, now time.Time) bool {
	if !it.AwaitsAnswer() || it.Call.Expires.IsZero() || now.Before(it.Call.Expires) {
		return false
	}
	it.Status = StatusDropped
	it.History = append(it.History, Change{At: now, Note: "expired: nobody answered in time"})
	return true
}

// Interrupted is what Recover writes on a draft whose answer was under way when the process ended.
const Interrupted = "interrupted: nocturn stopped while the answer was under way"

// Recover settles the drafts left in progress by a process that ended between claiming one and
// writing how it went: claimed by nobody alive, they would stay in progress for ever. A draft is
// answered once, and an approved call may have run before the end, so each is dropped with
// Interrupted as its error rather than put back to wait, where a second answer could run it twice.
// It returns them, for their runs to be told. Call once, when the workspace is wired, before anything
// claims.
func (s *Store) Recover() []Item {
	s.mu.Lock()
	var stale []string
	for id, it := range s.items {
		if it.Call != nil && it.Status == StatusInProgress && !s.claimed[id] {
			stale = append(stale, id)
		}
	}
	s.mu.Unlock()
	slices.Sort(stale)
	var out []Item
	for _, id := range stale {
		it, err := s.Update(id, "", func(it *Item) error {
			if it.Call == nil || it.Status != StatusInProgress || s.claimed[it.ID] {
				return ErrNotWaiting
			}
			it.Status = StatusDropped
			it.Call.Err = Interrupted
			it.History = append(it.History, Change{At: time.Now(), Note: Interrupted})
			return nil
		})
		if err != nil {
			continue
		}
		s.log.Warn("draft interrupted while it was answered; dropped", "id", id, "answer", it.Call.Answer)
		out = append(out, it)
	}
	return out
}

// put keeps it, writes the file and arms its timer; on a failed write nothing changes. Callers hold
// s.mu.
func (s *Store) put(it Item) error {
	old, had := s.items[it.ID]
	s.items[it.ID] = it
	if it.Status != StatusInProgress {
		delete(s.claimed, it.ID) // settled: the claim is over
	}
	if err := s.save(); err != nil {
		if had {
			s.items[it.ID] = old
		} else {
			delete(s.items, it.ID)
		}
		return err
	}
	s.arm(it)
	return nil
}

// save writes the file atomically, 0600. Callers hold s.mu.
func (s *Store) save() error {
	if s.path == "" {
		return nil
	}
	f := file{Version: version, Items: make([]Item, 0, len(s.items)), Collections: make([]Collection, 0, len(s.collections))}
	for _, it := range s.items {
		f.Items = append(f.Items, it)
	}
	for _, c := range s.collections {
		f.Collections = append(f.Collections, c)
	}
	slices.SortFunc(f.Collections, func(a, b Collection) int { return cmp.Or(a.Created.Compare(b.Created), cmp.Compare(a.ID, b.ID)) })
	slices.SortFunc(f.Items, func(a, b Item) int { return cmp.Or(a.Created.Compare(b.Created), cmp.Compare(a.ID, b.ID)) })
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	if err := fsutil.WriteFileAtomic(s.path, data, 0o600); err != nil {
		return fmt.Errorf("work: %w", err)
	}
	return nil
}

// checkItem refuses an item whose type is not registered or whose data does not fit it, a workflow
// without a valid status and assignee (or one on a type that has none), a collection there is not,
// and an item without a title. Callers hold s.mu.
func (s *Store) checkItem(it Item) error {
	t, ok := s.types.Type(it.Type)
	if !ok {
		return fmt.Errorf("work: type %q is not one there is (%s)", it.Type, makeable(s.types))
	}
	if strings.TrimSpace(it.Title) == "" {
		return errors.New("work: an item needs a title")
	}
	switch {
	case t.Workflow && !it.Status.Valid():
		return fmt.Errorf("work: status %q is not open, in-progress, waiting, done or dropped", it.Status)
	case t.Workflow && it.Assignee != Owner:
		if _, ok := AgentOf(it.Assignee); !ok {
			return fmt.Errorf("work: assignee %q is not %q or agent:<name>", it.Assignee, Owner)
		}
	case !t.Workflow && (it.Status != "" || it.Assignee != ""):
		return fmt.Errorf("work: a %s has no status or assignee", t.Name)
	}
	if t.Parked != (it.Call != nil) {
		return fmt.Errorf("work: a %s parks a call exactly when its type is a parked one", t.Name)
	}
	if t.Parked && it.Collection != "" {
		return fmt.Errorf("work: a %s lives in no collection", t.Name)
	}
	if it.Collection != "" {
		if _, ok := s.collections[it.Collection]; !ok {
			return fmt.Errorf("%w: %q", ErrNoCollection, it.Collection)
		}
	}
	return Validate(t, it.Data)
}

// newID is a random item id. It panics if crypto/rand fails, which on a healthy host never happens.
func newID() string {
	b := make([]byte, 5)
	if _, err := rand.Read(b); err != nil {
		panic("work: crypto/rand failed: " + err.Error())
	}
	return "w-" + hex.EncodeToString(b)
}
