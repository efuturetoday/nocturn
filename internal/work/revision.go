package work

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/efuturetoday/nocturn/internal/fsutil"
)

// Revisions are what an item said at each change of its content (Content), so an earlier version is
// never lost and can be put back. They are written by Update alone, whenever the content changed, and
// only ever appended: a restore is a new revision with the old content. Each item's are a file of
// their own beside work.json (revisionsDir/<id>.jsonl, one revision a line), read when a history is
// asked for and written when the content changes, never with the hot path of work.json.

// RevisionCap is how many revisions an item keeps; past it the oldest go.
const RevisionCap = 50

// revisionsDir is the folder of the items' revisions, beside the store's file.
const revisionsDir = "work-revisions"

// Errors a caller can tell apart.
var (
	// ErrNoRevision is a revision the item does not keep (never written, or past the cap).
	ErrNoRevision = errors.New("work: no such revision")
	// ErrCurrent is a restore of a revision that is what the item says now.
	ErrCurrent = errors.New("work: that revision is what the item says now")
	// ErrParked is a restore of a parked call, which is answered, never restored.
	ErrParked = errors.New("work: a parked call is answered, never restored")
)

// Revision is one version of an item's content: its number (counting up from 1, the item as made),
// when it was written, by whom (the holder of the change), an optional note, and the fields it
// changed against the content before it (Changed's keys; none for the first).
type Revision struct {
	Rev     int       `json:"rev"`
	At      time.Time `json:"at"`
	By      string    `json:"by,omitempty"`
	Note    string    `json:"note,omitempty"`
	Changed []string  `json:"changed,omitempty"`
	Content Content   `json:"content"`
}

// Revisions is the revisions item id keeps, oldest first. An item whose content never changed has
// one, the item as made.
func (s *Store) Revisions(id string) ([]Revision, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	it, ok := s.items[id]
	if !ok {
		return nil, ErrNotFound
	}
	revs, err := s.revs.read(id)
	if err != nil {
		return nil, err
	}
	if len(revs) == 0 {
		revs = []Revision{asMade(it)}
	}
	return revs, nil
}

// Restore puts revision rev of item id back: its content becomes the newest revision, noted
// "restored rev N", and nothing is deleted or rewritten. A collection that is gone since is not put
// back; the item stays where it is.
func (s *Store) Restore(id string, rev int, by string) (Item, error) {
	revs, err := s.Revisions(id)
	if err != nil {
		return Item{}, err
	}
	i := slices.IndexFunc(revs, func(r Revision) bool { return r.Rev == rev })
	if i < 0 {
		return Item{}, fmt.Errorf("%w: rev %d (it keeps %d to %d)", ErrNoRevision, rev, revs[0].Rev, revs[len(revs)-1].Rev)
	}
	old := revs[i].Content
	return s.Update(id, by, func(it *Item) error {
		if it.Call != nil {
			return ErrParked
		}
		c := old
		if _, ok := s.collections[c.Collection]; c.Collection != "" && !ok {
			c.Collection = it.Collection
		}
		if len(Changed(it.Content(), c)) == 0 {
			return ErrCurrent
		}
		it.SetContent(c)
		it.History = append(it.History, Change{At: time.Now(), By: by, Note: fmt.Sprintf("restored rev %d", rev)})
		return nil
	})
}

// asMade is an item's first revision, the item as made: written once its content first changes.
func asMade(it Item) Revision {
	return Revision{Rev: 1, At: it.Created, By: it.By, Content: it.Content()}
}

// revise writes the revision of the change from old to next, when its content changed: next's content
// by by at now, with the note of the history line the change added. The first change writes the item
// as made first. It returns how to take the revision back if the item is then not kept. Callers hold
// s.mu.
func (s *Store) revise(old, next Item, by string, now time.Time) (undo func(), err error) {
	changed := Changed(old.Content(), next.Content())
	if len(changed) == 0 {
		return func() {}, nil
	}
	kept, err := s.revs.read(old.ID)
	if err != nil {
		return nil, err
	}
	revs := slices.Clone(kept)
	if len(revs) == 0 {
		revs = append(revs, asMade(old))
	}
	revs = append(revs, Revision{
		Rev: revs[len(revs)-1].Rev + 1, At: now, By: by, Note: noteOf(old, next), Changed: changed, Content: next.Content(),
	})
	if over := len(revs) - RevisionCap; over > 0 {
		revs = revs[over:]
	}
	if err := s.revs.write(old.ID, revs); err != nil {
		return nil, err
	}
	return func() {
		if err := s.revs.write(old.ID, kept); err != nil {
			s.log.Warn("work: a revision of an item not kept stays", "id", old.ID, "err", err)
		}
	}, nil
}

// noteOf is the note of the last history line the change added: the change's own words.
func noteOf(old, next Item) string {
	for i := len(next.History) - 1; i >= len(old.History); i-- {
		if n := next.History[i].Note; n != "" {
			return n
		}
	}
	return ""
}

// revisions keeps the items' revisions: a file per item in dir, or in memory when dir is "".
type revisions struct {
	dir string
	mem map[string][]Revision
}

// file is the file of item id's revisions. An id is the store's own ("w-<hex>"); anything that could
// leave dir is refused.
func (r *revisions) file(id string) (string, error) {
	if id == "" || strings.ContainsAny(id, `/\`) || id == "." || id == ".." {
		return "", fmt.Errorf("work: %q is no item id", id)
	}
	return filepath.Join(r.dir, id+".jsonl"), nil
}

// read is item id's revisions, oldest first; none when it has none. A file that cannot be read is
// an error, never an empty history.
func (r *revisions) read(id string) ([]Revision, error) {
	if r.dir == "" {
		return slices.Clone(r.mem[id]), nil
	}
	path, err := r.file(id)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("work: %w", err)
	}
	return parseRevisions(path, data)
}

func parseRevisions(path string, data []byte) ([]Revision, error) {
	var out []Revision
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(nil, len(data)+1)
	for n := 1; sc.Scan(); n++ {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var rev Revision
		if err := json.Unmarshal(line, &rev); err != nil {
			return nil, fmt.Errorf("work: %s:%d: %w", path, n, err)
		}
		out = append(out, rev)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("work: %s: %w", path, err)
	}
	return out, nil
}

// write keeps revs as item id's revisions, atomically, 0600; none removes the file.
func (r *revisions) write(id string, revs []Revision) error {
	if r.dir == "" {
		if len(revs) == 0 {
			delete(r.mem, id)
		} else {
			r.mem[id] = slices.Clone(revs)
		}
		return nil
	}
	path, err := r.file(id)
	if err != nil {
		return err
	}
	if len(revs) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("work: %w", err)
		}
		return nil
	}
	var b bytes.Buffer
	for _, rev := range revs {
		line, err := json.Marshal(rev)
		if err != nil {
			return err
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	if err := os.MkdirAll(r.dir, 0o700); err != nil {
		return fmt.Errorf("work: %w", err)
	}
	if err := fsutil.WriteFileAtomic(path, b.Bytes(), 0o600); err != nil {
		return fmt.Errorf("work: %w", err)
	}
	return nil
}

// refs is every attachment ref a kept revision holds. A file that cannot be read is an error, so a
// sweep spares everything rather than a file an old version still shows.
func (r *revisions) refs() (map[string]bool, error) {
	out := map[string]bool{}
	add := func(revs []Revision) {
		for _, rev := range revs {
			for _, a := range rev.Content.Attachments {
				out[a.Ref] = true
			}
		}
	}
	if r.dir == "" {
		for _, revs := range r.mem {
			add(revs)
		}
		return out, nil
	}
	entries, err := os.ReadDir(r.dir)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, fmt.Errorf("work: %w", err)
	}
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".jsonl" {
			continue
		}
		path := filepath.Join(r.dir, e.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("work: %w", err)
		}
		revs, err := parseRevisions(path, data)
		if err != nil {
			return nil, err
		}
		add(revs)
	}
	return out, nil
}
