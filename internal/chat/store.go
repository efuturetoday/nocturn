// Package chat persists conversations and multiplexes them — the layer agentkit deliberately leaves
// to the consumer. agentkit.Session already loads and saves its transcript through an agentkit.Store
// (WithStore); this package supplies a file-backed one that also carries chat metadata (name, turns,
// timestamps, source), and a Manager that starts and resumes sessions over it.
package chat

import (
	"cmp"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/fsutil"
)

// ErrInvalidID rejects a chat id that isn't a safe filename — a client mints its own ids, so the
// store never trusts one: only non-empty lowercase hex reaches the filesystem (no separators, "..").
var ErrInvalidID = errors.New("chat: invalid id")

// ValidID reports whether id is a safe chat id (non-empty lowercase hex). The server validates a
// client-supplied id with this before it is ever used as a transcript key / filename.
func ValidID(id string) bool {
	if id == "" {
		return false
	}
	for _, r := range id {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return false
		}
	}
	return true
}

const (
	ext          = ".json" // chat transcript file extension
	nameLimit    = 40      // max runes of the first message kept as a chat name
	previewLimit = 80      // max runes of the last message kept as a list preview
)

// Source is who a store's chats belong to. It is a property of the store instance (set once with
// WithSource), stamped into each chat's Meta — so a merged listing across stores is self-describing
// without any per-chat plumbing.
type Source string

const (
	SourceUser  Source = "user"
	SourceAgent Source = "agent"
)

// Meta is a chat's metadata, kept alongside its transcript. The Name is derived from the first user
// message (chats are message-first: born from what you say, never created empty).
type Meta struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Source  Source    `json:"source"`
	Agent   string    `json:"agent,omitempty"` // the owning agent's name (agent runs only); "" = a user chat
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
	Read    time.Time `json:"read,omitzero"` // shared read cursor; unread when Updated is later
	Turns   int       `json:"turns"`
	Preview string    `json:"preview,omitempty"` // last message's first line, for the list (à la Apple Mail)
	// Err is how the last turn ended when it did not end well ("" = it did): what an agent run's
	// outcome is, read from the list without opening the transcript.
	Err string `json:"err,omitempty"`
	Settings
}

// Settings is how a chat's turns are answered: the model preset it runs on and its reasoning effort,
// each "" for the default. A chat keeps them in its Meta (Configure; an agent run is stamped with its
// agent's at SetOwner), and every turn of its session asks them anew, so a change reaches the next
// message. A submit may still override either for one turn.
type Settings struct {
	Model  string          `json:"model,omitempty"`
	Effort agentkit.Effort `json:"effort,omitempty"`
}

// ToolNode is one captured tool call in a turn's forest — an OBSERVABILITY artifact, kept beside the
// agentkit transcript but NOT part of it (the transcript is re-sent to the LLM; this never is). Parent
// is the enclosing live call id (0 = top level), so it reconstructs the nesting the live event stream
// shows — INCLUDING nested host-bridge calls (code_run→http_read) and sub-agent internals, neither of
// which ever reaches the transcript.
//
// It is also where what a call SHOWED the person is kept (Blocks: a chart, a table, a page, from
// agentkit.Show), because a block belongs to the call that drew it, nested or not, and must never be
// re-sent to the model the way the transcript is.
type ToolNode struct {
	ID         uint64           `json:"id"`
	Parent     uint64           `json:"parent"`
	Tool       string           `json:"tool"`
	Args       string           `json:"args,omitempty"`
	Result     string           `json:"result,omitempty"`
	Err        string           `json:"err,omitempty"`
	DurationMs int64            `json:"durationMs,omitempty"`
	Blocks     []agentkit.Block `json:"blocks,omitempty"`
}

// record is the on-disk shape: metadata, the agentkit transcript, and the per-turn tool forest. Tools
// holds one group per turn, index-aligned to the turns (which are 1:1 with the transcript's user
// messages) — the client zips group k onto the k-th turn's assistant bubble.
type record struct {
	Meta     Meta               `json:"meta"`
	Messages []agentkit.Message `json:"messages"`
	Tools    [][]ToolNode       `json:"tools,omitempty"`
}

// Store is a file-backed agentkit.Store: one JSON file per chat under dir. A chat's file appears on
// its first save, never before. Every chat it saves is stamped with the store's Source.
type Store struct {
	dir      string
	source   Source
	mu       sync.Mutex
	onSave   func(Meta)     // fired (outside the lock) after every persist, for pushing chat activity
	onDelete func([]string) // fired (outside the lock) with the attachment refs of a deleted chat
}

// OnSave registers a callback run after every persist (a turn save, a markRead), for broadcasting
// chat activity. Guarded by s.mu: the daemon wires this from serve.Serve while agent-scheduler
// goroutines that call Save (hence fireSaved) are already running, so the write must synchronize
// with the read in fireSaved.
func (s *Store) OnSave(fn func(Meta)) {
	s.mu.Lock()
	s.onSave = fn
	s.mu.Unlock()
}

func (s *Store) fireSaved(m Meta) {
	s.mu.Lock()
	fn := s.onSave
	s.mu.Unlock()
	if fn != nil {
		fn(m)
	}
}

// OnDelete registers a callback run after a chat that carried images or recordings is deleted, with
// their refs, so whoever keeps them can let go of the ones no other chat holds. Set once, at wiring
// time.
func (s *Store) OnDelete(fn func(refs []string)) {
	s.mu.Lock()
	s.onDelete = fn
	s.mu.Unlock()
}

// Option configures a Store.
type Option func(*Store)

// WithSource sets the source stamped into every chat this store saves (default SourceUser). A
// workspace opens one store per source — user chats and agent runs live in separate dirs.
func WithSource(s Source) Option { return func(st *Store) { st.source = s } }

// NewStore opens (creating if needed) a chat store rooted at dir.
func NewStore(dir string, opts ...Option) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{dir: dir, source: SourceUser}
	for _, o := range opts {
		o(s)
	}
	return s, nil
}

func (s *Store) path(id string) string { return filepath.Join(s.dir, id+ext) }

// Save persists the transcript for id. On the first save (new record) it stamps Created, the store's
// Source, and the Name derived from the first user message; every save bumps Updated and Turns.
// agentkit calls this once per turn, so it is the per-turn metadata hook.
func (s *Store) Save(id string, msgs []agentkit.Message) error {
	s.mu.Lock()
	rec, err := s.read(id)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	now := time.Now()
	if rec == nil {
		rec = &record{Meta: Meta{ID: id, Name: nameFrom(msgs), Source: s.source, Created: now}}
	} else if rec.Meta.Name == "" {
		rec.Meta.Name = nameFrom(msgs) // a run stamped by SetOwner before any Touch: name it now
	}
	rec.Messages = msgs
	rec.Meta.Updated = now
	rec.Meta.Turns++
	rec.Meta.Preview = previewFrom(msgs)
	err = s.write(rec)
	meta := rec.Meta
	s.mu.Unlock()
	if err == nil {
		s.fireSaved(meta)
	}
	return err
}

// Touch bumps a chat's Updated + Preview from a just-submitted user message, before its turn ends —
// so the chat rises in every device's list the moment it is sent, not only when the answer lands. On
// a new chat it creates the record (Created, the store's Source, Name derived from the text); it never
// changes Messages or Turns — the turn's Save does that at close (which then overwrites Preview with
// the answer and does Turns++). Fires the save callback, so the activity broadcast reaches every
// device through the same path as Save.
func (s *Store) Touch(id, text string) error {
	s.mu.Lock()
	rec, err := s.read(id)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	now := time.Now()
	msgs := []agentkit.Message{{Role: agentkit.RoleUser, Content: text}} // reuse nameFrom/previewFrom
	if rec == nil {
		rec = &record{Meta: Meta{ID: id, Name: nameFrom(msgs), Source: s.source, Created: now}}
	} else if rec.Meta.Name == "" {
		// An agent run's record is created empty by SetOwner (to stamp the owner before the session
		// opens); its name is set here on the first Touch — otherwise it would list nameless.
		rec.Meta.Name = nameFrom(msgs)
	}
	rec.Meta.Updated = now
	rec.Meta.Preview = previewFrom(msgs) // the latest message is the user's own, until the turn answers
	err = s.write(rec)
	meta := rec.Meta
	s.mu.Unlock()
	if err == nil {
		s.fireSaved(meta)
	}
	return err
}

// AppendTools appends one turn's captured tool forest (may be empty, to stay index-aligned with the
// turns). A no-op if the chat has no transcript yet. It shares s.mu with Save so the read-modify-write
// never races: Save preserves rec.Tools, AppendTools preserves rec.Messages. It does NOT bump Meta or
// fire the save callback — the turn's Save already did that; this is a pure observability sidecar.
func (s *Store) AppendTools(id string, nodes []ToolNode) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, err := s.read(id)
	if err != nil || rec == nil {
		return err
	}
	rec.Tools = append(rec.Tools, nodes)
	return s.write(rec)
}

// LoadTools returns the per-turn tool forest for id (nil if none), for rebuilding the nested forest on
// snapshot.
func (s *Store) LoadTools(id string) ([][]ToolNode, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, err := s.read(id)
	if err != nil || rec == nil {
		return nil, err
	}
	return rec.Tools, nil
}

// MarkRead advances the shared read cursor to the chat's Updated, clearing its unread state (on every
// device, once the activity broadcast reaches them). A no-op if the chat is unknown OR already read up
// to Updated — the latter guard matters: without it, marking an already-read chat still writes and
// broadcasts a chat.activity, which a viewing client can echo back into another markRead (a tight
// loop). Marking-read what is already read changes nothing, so it neither writes nor broadcasts.
func (s *Store) MarkRead(id string) error {
	s.mu.Lock()
	rec, err := s.read(id)
	if err != nil || rec == nil {
		s.mu.Unlock()
		return err
	}
	if rec.Meta.Read.Equal(rec.Meta.Updated) {
		s.mu.Unlock()
		return nil // already read up to the latest — no change, no write, no broadcast
	}
	rec.Meta.Read = rec.Meta.Updated
	err = s.write(rec)
	meta := rec.Meta
	s.mu.Unlock()
	if err == nil {
		s.fireSaved(meta)
	}
	return err
}

// Load returns the stored transcript for id, or nil (empty, not an error) if the chat has no file
// yet.
func (s *Store) Load(id string) ([]agentkit.Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, err := s.read(id)
	if err != nil || rec == nil {
		return nil, err
	}
	return rec.Messages, nil
}

// OwnerOf returns the agent that owns the run id (Meta.Agent), or "" for a user chat or an unknown
// id. The agent manager's runtime resolver reads it to spin a run under its declaring agent's runtime.
func (s *Store) OwnerOf(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, err := s.read(id)
	if err != nil || rec == nil {
		return ""
	}
	return rec.Meta.Agent
}

// SetOwner stamps the owning agent's name on a run, and the settings its agent declares, creating the
// record if needed. It runs BEFORE the run's session is opened, so the manager's resolver (via
// OwnerOf) sees the owner on the first resolve and the first turn runs on the agent's model; a later
// Touch/Save preserves both (both keep an existing record's Meta). It does not fire the save callback
// — no list-visible change happens until the run's first Touch.
func (s *Store) SetOwner(id, agent string, settings Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, err := s.read(id)
	if err != nil {
		return err
	}
	now := time.Now()
	if rec == nil {
		rec = &record{Meta: Meta{ID: id, Source: s.source, Created: now}}
	}
	rec.Meta.Agent = agent
	rec.Meta.Settings = settings
	return s.write(rec)
}

// Configure sets how a chat's turns are answered, creating its record if the chat has not begun: a
// person may pick a model before the first message. Such a record has no name yet and is not listed
// (Metas) until that message gives it one; only a chat that is listed fires the save callback, so no
// device is shown a chat nobody has written in.
func (s *Store) Configure(id string, settings Settings) error {
	s.mu.Lock()
	rec, err := s.read(id)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	if rec == nil {
		rec = &record{Meta: Meta{ID: id, Source: s.source, Created: time.Now()}}
	}
	rec.Meta.Settings = settings
	err = s.write(rec)
	meta := rec.Meta
	s.mu.Unlock()
	if err == nil && meta.Name != "" {
		s.fireSaved(meta)
	}
	return err
}

// Settings returns how chat id's turns are answered; a chat without a record, or one that cannot be
// read, has the default settings (the zero value).
func (s *Store) Settings(id string) Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, err := s.read(id)
	if err != nil || rec == nil {
		return Settings{}
	}
	return rec.Meta.Settings
}

// AttachmentRefs is the set of every image and recording ref any chat of this store carries, for
// deciding which kept files are still wanted.
func (s *Store) AttachmentRefs() (map[string]bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}
	refs := map[string]bool{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ext) {
			continue
		}
		rec, err := s.read(strings.TrimSuffix(e.Name(), ext))
		if err != nil {
			// A record that cannot be read may still hold attachments: refuse to answer rather than let
			// a caller delete them.
			return nil, err
		}
		for _, ref := range attachmentRefs(rec) {
			refs[ref] = true
		}
	}
	return refs, nil
}

// attachmentRefs lists the refs of the images and recordings rec's messages carry.
func attachmentRefs(rec *record) []string {
	if rec == nil {
		return nil
	}
	var refs []string
	for _, m := range rec.Messages {
		for _, img := range m.Images {
			refs = append(refs, img.Ref)
		}
		if m.Audio != nil {
			refs = append(refs, m.Audio.Ref)
		}
	}
	return refs
}

// List returns every stored chat id.
func (s *Store) List() ([]string, error) {
	metas, err := s.Metas()
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(metas))
	for i, m := range metas {
		ids[i] = m.ID
	}
	return ids, nil
}

// Metas returns every chat's metadata, most-recently-updated first.
func (s *Store) Metas() ([]Meta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}
	metas := []Meta{} // never nil, so the wire carries [] not null
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ext) {
			continue
		}
		rec, err := s.read(strings.TrimSuffix(e.Name(), ext))
		// A record without a name has not begun: it was configured or stamped before anything was
		// said in it, and listing it would show an empty chat.
		if err != nil || rec == nil || rec.Meta.Name == "" {
			continue
		}
		metas = append(metas, rec.Meta)
	}
	sort.Slice(metas, func(i, j int) bool { return metas[i].Updated.After(metas[j].Updated) })
	return metas, nil
}

// SetErr records how the last turn of a chat ended: the error text, or "" for a turn that ended well.
// A chat that is unknown, or already says so, is left alone and does not fire the save callback.
func (s *Store) SetErr(id, text string) error {
	s.mu.Lock()
	rec, err := s.read(id)
	if err != nil || rec == nil || rec.Meta.Err == text {
		s.mu.Unlock()
		return err
	}
	rec.Meta.Err = text
	err = s.write(rec)
	meta := rec.Meta
	s.mu.Unlock()
	if err == nil {
		s.fireSaved(meta)
	}
	return err
}

// ErrNoTurn refuses a retry of a chat that holds no message of the owner's to run again.
var ErrNoTurn = errors.New("chat: no turn to run again")

// ErrStale refuses a retry of a turn that is no longer the chat's last: another turn ended, or the
// turn was retried, since it was read.
var ErrStale = errors.New("chat: the last turn changed since it was read; read it again")

// Turn is a chat's last turn as LastTurn read it: the owner's message, and where the turn stood in
// the transcript, which Retry checks before it drops anything.
type Turn struct {
	Message agentkit.Message
	at, n   int // the message's index, and how many messages the transcript held
}

// lastTurn is chat id's last turn: the transcript's last user message, which agentkit appends before
// the turn runs and persists with whatever the turn produced, failure or not. ErrNoTurn when the chat
// is unknown or holds no user message.
func (s *Store) lastTurn(id string) (Turn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, err := s.read(id)
	if err != nil {
		return Turn{}, err
	}
	i := lastTurnAt(rec)
	if i < 0 {
		return Turn{}, ErrNoTurn
	}
	return Turn{Message: rec.Messages[i], at: i, n: len(rec.Messages)}, nil
}

// dropLastTurn takes chat id's last turn, failed or not, out of its record, so the turn can run again on the
// transcript before it: the owner's message and everything after it (the partial answer, the tool
// calls and results it persisted) go, the turn's tool forest group with them, the turn's count is
// taken back and Err is cleared. The retried turn appends the message again, once. It returns the new
// metadata and does NOT fire the save callback: the Manager calls it under its own lock and announces
// it after. It drops only turn, the one lastTurn read: ErrStale when the transcript moved on since,
// so a turn that ended in between is never the one dropped. Reading and dropping are one step under
// the store's lock.
func (s *Store) dropLastTurn(id string, turn Turn) (Meta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, err := s.read(id)
	if err != nil {
		return Meta{}, err
	}
	i := lastTurnAt(rec)
	if i < 0 {
		return Meta{}, ErrNoTurn
	}
	if i != turn.at || len(rec.Messages) != turn.n {
		return Meta{}, ErrStale
	}
	rec.Messages = rec.Messages[:i]
	// The forest is index-aligned to the user messages: keep one group per message that stays.
	turns := 0
	for _, m := range rec.Messages {
		if m.Role == agentkit.RoleUser {
			turns++
		}
	}
	if len(rec.Tools) > turns {
		rec.Tools = rec.Tools[:turns]
	}
	rec.Meta.Turns = max(rec.Meta.Turns-1, 0)
	rec.Meta.Preview = previewFrom(rec.Messages)
	rec.Meta.Err = ""
	if err := s.write(rec); err != nil {
		return Meta{}, err
	}
	return rec.Meta, nil
}

// lastTurnAt is the index of the owner's message of rec's last turn, -1 when there is none.
func lastTurnAt(rec *record) int {
	if rec == nil {
		return -1
	}
	for i, m := range slices.Backward(rec.Messages) {
		if m.Role == agentkit.RoleUser {
			return i
		}
	}
	return -1
}

// MaxNameRunes is the longest name a person may give a chat.
const MaxNameRunes = 120

// ErrInvalidName is a name that is empty, spans lines or is longer than MaxNameRunes.
var ErrInvalidName = errors.New("chat: a name is one line of 1 to 120 characters")

// Rename sets a chat's display name, which is what a person calls it and nothing else: the transcript
// and the id stay. A chat that does not exist is left alone. The save callback fires, so every device's
// list shows the new name.
func (s *Store) Rename(id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > MaxNameRunes || strings.ContainsAny(name, "\r\n") {
		return ErrInvalidName
	}
	s.mu.Lock()
	rec, err := s.read(id)
	if err != nil || rec == nil {
		s.mu.Unlock()
		return err
	}
	rec.Meta.Name = name
	err = s.write(rec)
	meta := rec.Meta
	s.mu.Unlock()
	if err == nil {
		s.fireSaved(meta)
	}
	return err
}

// PruneAgent caps how many runs one agent keeps: it deletes all but the keepN most-recently-updated
// records owned by agent (Meta.Agent == agent), oldest first. Runs of other agents and user chats are
// untouched. Returns the number deleted. A keepN <= 0 deletes every run of the agent. This is how an
// unbounded firing history (a cron agent runs forever) is bounded — the runs are an audit tail, not a
// permanent archive.
func (s *Store) PruneAgent(agent string, keepN int) (int, error) {
	metas, err := s.Metas() // newest-first; takes its own lock, released before the deletes below
	if err != nil {
		return 0, err
	}
	kept, deleted := 0, 0
	for _, m := range metas {
		if m.Agent != agent {
			continue
		}
		if kept < keepN {
			kept++
			continue
		}
		if err := s.Delete(m.ID); err != nil {
			return deleted, err
		}
		deleted++
	}
	return deleted, nil
}

// Delete removes a chat's file and then tells OnDelete which images and recordings it carried. A missing chat is not
// an error.
func (s *Store) Delete(id string) error {
	if !ValidID(id) {
		return ErrInvalidID
	}
	s.mu.Lock()
	// Read before removing, to know its attachments; a record that cannot be read is removed all the
	// same and its attachments are left for a later sweep.
	rec, _ := s.read(id)
	if err := os.Remove(s.path(id)); err != nil && !os.IsNotExist(err) {
		s.mu.Unlock()
		return err
	}
	fn := s.onDelete
	s.mu.Unlock()
	if refs := attachmentRefs(rec); len(refs) > 0 && fn != nil {
		fn(refs)
	}
	return nil
}

// read loads a chat record, returning (nil, nil) when the file does not exist. Callers hold s.mu.
func (s *Store) read(id string) (*record, error) {
	if !ValidID(id) {
		return nil, ErrInvalidID
	}
	data, err := os.ReadFile(s.path(id))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var rec record
	if err := json.Unmarshal(data, &rec); err != nil {
		return nil, err
	}
	return &rec, nil
}

// write persists a chat record (write then rename). Callers hold s.mu.
func (s *Store) write(rec *record) error {
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(s.path(rec.Meta.ID), data, 0o600)
}

// previewFrom is the last user/assistant message's first line, trimmed to previewLimit — the
// "what happened last" hint for the chat list (like Apple Mail), far more telling than a turn count.
func previewFrom(msgs []agentkit.Message) string {
	for _, m := range slices.Backward(msgs) {

		if m.Role != agentkit.RoleUser && m.Role != agentkit.RoleAssistant {
			continue
		}
		line := strings.TrimSpace(strings.SplitN(heading(m), "\n", 2)[0])
		if line == "" {
			continue
		}
		if r := []rune(line); len(r) > previewLimit {
			line = strings.TrimSpace(string(r[:previewLimit])) + "…"
		}
		return line
	}
	return ""
}

// heading is m as a list names and previews it: its words, or the label its context stands as when it
// carries no words (an agent run's start, a wake).
func heading(m agentkit.Message) string { return cmp.Or(m.Said(), m.ContextLabel) }

// nameFrom derives a chat name from its first user message: the first line, trimmed to nameLimit.
func nameFrom(msgs []agentkit.Message) string {
	for _, m := range msgs {
		if m.Role != agentkit.RoleUser {
			continue
		}
		line := strings.TrimSpace(strings.SplitN(heading(m), "\n", 2)[0])
		if r := []rune(line); len(r) > nameLimit {
			line = strings.TrimSpace(string(r[:nameLimit])) + "…"
		}
		if line != "" {
			return line
		}
	}
	return "chat"
}

var _ agentkit.Store = (*Store)(nil)
