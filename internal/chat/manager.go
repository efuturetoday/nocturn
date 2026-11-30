package chat

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/runtime"
	"github.com/efuturetoday/nocturn/internal/turnctx"
)

// idleTTL: a live session with no running turn is unloaded this long after its last turn ended. It
// reloads from the store on the next open — bounding memory without ever touching a running turn.
const idleTTL = 10 * time.Minute

// Manager owns a workspace's LIVE chat sessions, keyed by chat id. A session is SERVER-owned: it runs
// on context.Background() (never a request/connection ctx) and lives until it is explicitly closed —
// so a turn survives client disconnects, chat switches and reconnects. A connection never owns or
// closes a session; it only observes the event stream the Manager forwards (see OnEvent). Idle
// sessions are reaped after idleTTL; a session with a running turn is never reaped. This is the
// live-session lifecycle agentkit deliberately leaves to the consumer (see agentkit WithStore).
//
// No context.Context is stored (Go: don't put a ctx in a struct) — the session keeps its own cancel,
// and the Manager tracks + closes; CloseAll is the single global stop.
type Manager struct {
	resolve func(id string) *runtime.Runtime // the runtime a chat id spins under (see NewManager)
	store   *Store
	log     *slog.Logger

	mu     sync.Mutex
	active map[string]*live // by chat id
	emit   func(chatID string, ev agentkit.Event)
	retry  func(chatID string)
	wg     sync.WaitGroup // one per running pump; CloseAll waits so no session outlives shutdown
	stop   chan struct{}  // closed once by CloseAll to stop the reaper
	closed bool
}

// live is one running/idle session plus the idle bookkeeping the reaper reads AND the IN-FLIGHT turn
// state, so a client that reopens the chat mid-turn can be handed the running turn instead of a stale
// transcript that ends before it. The daemon does NOT materialize a render model of the running turn:
// it buffers the turn's raw events and replays them, so the answer/reasoning/tool nesting are folded
// by the ONE client-side reducer that also drives the live stream (no server-side second fold to keep
// in sync). `forest` stays because it structures the turn's tool calls for PERSISTENCE at close (an
// observability artifact beside the transcript), not to render. All fields are guarded by Manager.mu.
type live struct {
	sess      *agentkit.Session
	running   bool
	settling  bool // the turn has ended and its outcome (forest, Err) is still being written
	idleSince time.Time

	// in-flight turn (guarded by Manager.mu); cleared on TurnEnd(frame 0)
	input  agentkit.Input   // the running turn's user message — not yet persisted, not a stream event
	events []agentkit.Event // the turn's events so far, replayed to a client reopening mid-turn
	forest *forest          // the turn's tool calls (nested) — for PERSISTING the forest group at close

	// pending are the inputs submitted and not started yet, oldest first: a turn submitted while
	// another runs waits in the session's queue, and each TurnStart(frame 0) takes the oldest as its
	// input.
	pending []agentkit.Input
}

// submitted reports whether an input was recorded for a turn that has not ended: the running one's,
// or one queued behind it. Guarded by Manager.mu.
func (lv *live) submitted() bool { return given(lv.input) || len(lv.pending) > 0 }

// given reports whether in carries anything a turn runs on.
func given(in agentkit.Input) bool {
	return in.Text != "" || in.Context != "" || len(in.Images) > 0 || in.Audio != nil
}

// queued is the input a client reopening now is shown: the running turn's, else the oldest queued
// one, which runs next. Guarded by Manager.mu.
func (lv *live) queued() agentkit.Input {
	if !given(lv.input) && len(lv.pending) > 0 {
		return lv.pending[0]
	}
	return lv.input
}

// busy reports whether a turn is submitted (running or queued), running, or still writing its
// outcome. Guarded by Manager.mu.
func (lv *live) busy() bool { return lv.running || lv.settling || lv.submitted() }

// ErrBusy refuses a retry while the chat has a turn submitted or running.
var ErrBusy = errors.New("chat: a turn is running")

// ErrClosed refuses a retry once the manager is closed.
var ErrClosed = errors.New("chat: this chat manager is closed")

// NewManager builds a Manager over a per-chat runtime resolver and a Store and starts its
// idle-session reaper. resolve reports which runtime a chat id spins under: a user manager returns a
// constant (the workspace root runtime); an agent manager returns the owning agent's runtime (keyed
// by the run's Meta.Agent), which is what lets one agent run per its own cage/gate/persona. Call
// CloseAll on shutdown to stop the reaper and close every live session.
func NewManager(resolve func(id string) *runtime.Runtime, store *Store, log *slog.Logger) *Manager {
	m := &Manager{
		resolve: resolve,
		store:   store,
		log:     log.With("component", "chat"),
		active:  map[string]*live{},
		stop:    make(chan struct{}),
	}
	go m.reap()
	return m
}

// OnEvent registers the sink every live session's events are forwarded to (chat id + event) — the
// server broadcasts them to connected clients. Set once, at wiring time, before serving.
func (m *Manager) OnEvent(fn func(chatID string, ev agentkit.Event)) {
	m.mu.Lock()
	m.emit = fn
	m.mu.Unlock()
}

// OnRetry registers the sink told that a chat's last turn was dropped for a retry (Retry), after
// the drop and before the turn that replaces it starts — so a surface showing the chat takes the
// turn's answer away before the new one streams in. Set once, at wiring time.
func (m *Manager) OnRetry(fn func(chatID string)) {
	m.mu.Lock()
	m.retry = fn
	m.mu.Unlock()
}

// Open returns the live session for id — the SAME one if it is already live (so a running turn is
// shared, never duplicated), else a fresh session (transcript loaded from the store) whose pump is
// started. It never submits.
func (m *Manager) Open(id string) *agentkit.Session {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.openLocked(id)
}

func (m *Manager) openLocked(id string) *agentkit.Session {
	if lv := m.active[id]; lv != nil {
		return lv.sess
	}
	// Fail closed after CloseAll. Until a workspace could be deleted while the process ran on, the
	// only caller of CloseAll was daemon shutdown and this could not be reached; now a connection that
	// resolved the workspace pointer a moment before it was closed can still arrive here, and without
	// this it would get a brand-new session whose pump runs forever and whose store writes land in a
	// directory already renamed into the trash.
	if m.closed {
		m.log.Warn("session refused: this chat manager is closed", "chat", id)
		return nil
	}
	// Background, not a request ctx: the session outlives any connection; only Close ends it. The
	// chat id is stamped on the ctx so the wake tool can resume THIS chat by id — a plain tag, no
	// resume logic here (the manager stays wake-agnostic).
	//
	// The chat's settings are asked once per turn rather than read here, so a model or effort changed
	// while the session is open (Configure) answers the next message, whichever path submits it — a
	// device, a wake, the terminal.
	ctx := turnctx.WithChatID(context.Background(), id)
	sess := m.resolve(id).Session(ctx,
		agentkit.WithStore(m.store, id),
		agentkit.WithModelFunc(func() string { return m.store.Settings(id).Model }),
		agentkit.WithEffortFunc(func() agentkit.Effort { return m.store.Settings(id).Effort }),
	)
	lv := &live{sess: sess, idleSince: time.Now()}
	m.active[id] = lv
	m.wg.Add(1)
	go m.pump(id, lv)
	m.log.Debug("session opened", "chat", id)
	return lv.sess
}

// Submit sends an input to chat id (opening it if needed) and records it as a turn's user message,
// so a client that reopens before the turn ends still sees the message and the running state (the
// transcript only gets it at TurnEnd). A chat whose turn is running queues it: the session runs it
// next, and until then the chat counts as busy. Every caller mints its own id with NewID: only Submit
// records the in-flight input, so a path that skipped it would leave a reopening client looking at a
// running turn whose question is missing. The input's model and effort, when set, override the chat's
// settings for this turn alone.
func (m *Manager) Submit(id string, in agentkit.Input) {
	m.mu.Lock()
	sess := m.openLocked(id)
	if lv := m.active[id]; lv != nil {
		lv.pending = append(lv.pending, in)
	}
	m.mu.Unlock()
	if sess == nil {
		return // the manager is closed; openLocked said so
	}
	m.touch(id, heading(in.Message()))
	sess.Submit(in)
}

// LastTurn returns chat id's last turn, the owner's message in it, which Retry runs again: ErrBusy
// while a turn is submitted or running, ErrNoTurn when the chat has none.
func (m *Manager) LastTurn(id string) (Turn, error) {
	m.mu.Lock()
	lv := m.active[id]
	busy := lv != nil && lv.busy()
	m.mu.Unlock()
	if busy {
		return Turn{}, ErrBusy
	}
	return m.store.lastTurn(id)
}

// Retry runs chat id's last turn again, failed or not (a failed one is retried, a good one
// regenerated), on the existing transcript: it drops what the turn left
// (the owner's message and the answer after it, Store.dropLastTurn), clears the chat's Err, and submits in on a session loaded from the store as it now is — so the store and the
// model see the owner's message once. turn is what LastTurn read and in its message as the chat's
// current model takes it; in's model and effort are ignored, so the turn runs on the chat's settings
// as they are now, a model changed since included. Checking that turn is still the chat's last and
// dropping it are one step, under the manager's lock and the store's: a turn that ended since
// LastTurn is never dropped for the older message (ErrStale). A live session is replaced: its
// history still holds the dropped turn. ErrBusy while a turn is submitted or running, ErrNoTurn when
// the chat has no turn, ErrClosed after CloseAll. OnRetry is told before the turn starts; the turn
// streams as any other.
func (m *Manager) Retry(id string, turn Turn, in agentkit.Input) error {
	in.Model, in.Effort = "", "" // the chat's settings answer a retry, never a per-turn override
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return ErrClosed
	}
	stale := m.active[id]
	if stale != nil && stale.busy() {
		m.mu.Unlock()
		return ErrBusy
	}
	meta, err := m.store.dropLastTurn(id, turn)
	if err != nil {
		m.mu.Unlock()
		return err
	}
	delete(m.active, id)
	sess := m.openLocked(id)
	m.active[id].pending = []agentkit.Input{in}
	retried := m.retry
	m.mu.Unlock()
	if stale != nil {
		stale.sess.Close() // idle: its pump exits once the stream closes
	}
	m.log.Info("turn retried", "chat", id)
	m.store.fireSaved(meta)
	if retried != nil {
		retried(id)
	}
	m.touch(id, heading(in.Message()))
	sess.Submit(in)
	return nil
}

// Configure sets how chat id's turns are answered from its next message on (Store.Configure).
func (m *Manager) Configure(id string, settings Settings) error {
	return m.store.Configure(id, settings)
}

// Settings returns how chat id's turns are answered.
func (m *Manager) Settings(id string) Settings { return m.store.Settings(id) }

// Fire starts an agent run: it stamps the run's owner (so the runtime resolver spins it under that
// agent's runtime), opens a fresh live session, and submits the task in, its Context what the model
// is given to go with it — after which the run behaves exactly like any chat (its pump persists the
// transcript, builds the forest, and streams events to OnEvent). It is fire-and-forget: the run outlives the caller (the session runs on the manager's own
// background ctx), so a scheduled or manually-triggered run is unaffected by a connection closing.
// Intended for the agent manager; agentName must be the run's owning agent, settings what it declares.
func (m *Manager) Fire(id, agentName string, settings Settings, in agentkit.Input) {
	m.mu.Lock()
	// The owner is stamped INSIDE the critical section, and before openLocked because the resolver
	// reads it back through OwnerOf. Outside it, a Fire racing CloseAll would write an owner record
	// for a manager that is already shut — into a store whose directory a workspace delete may have
	// moved to .trash — and only then discover there is no session to run it in.
	var sess *agentkit.Session
	if !m.closed {
		if err := m.store.SetOwner(id, agentName, settings); err != nil {
			m.mu.Unlock()
			m.log.Error("agent run: stamping owner failed", "chat", id, "agent", agentName, "err", err)
			return
		}
		sess = m.openLocked(id)
		if lv := m.active[id]; lv != nil {
			lv.pending = append(lv.pending, in)
		}
	}
	m.mu.Unlock()
	if sess == nil {
		return // the manager is closed; openLocked said so
	}
	m.log.Info("agent run fired", "chat", id, "agent", agentName)
	m.touch(id, heading(in.Message()))
	sess.Submit(in)
}

// touch bumps the chat's list metadata (Updated + Preview) from the submitted text so the chat rises
// in every device's list the moment it is sent — not only when the turn ends. Best-effort: a failure
// here must not scuttle the turn (the transcript persists at close regardless), so it is logged and
// swallowed. Called OUTSIDE m.mu — Store.Touch takes its own lock and broadcasts the activity.
func (m *Manager) touch(id, text string) {
	if err := m.store.Touch(id, text); err != nil {
		m.log.Warn("chat touch failed", "chat", id, "err", err)
	}
}

// Cancel aborts the RUNNING turn of a live chat (the stop button) — turn-scoped: the session stays
// open for the next message. A no-op for a chat that is not live.
func (m *Manager) Cancel(id string) {
	m.mu.Lock()
	lv := m.active[id]
	m.mu.Unlock()
	if lv != nil {
		m.log.Info("turn cancelled", "chat", id)
		lv.sess.Cancel()
	}
}

// pump drains one session's event stream — ALWAYS, whether or not a client is watching, so a turn
// never blocks on a full channel — buffers the in-flight turn's events (see observe), flushes the
// tool forest at each turn's close, and forwards each event to emit. It exits when the session is
// closed (Delete / reaper / CloseAll), which closes the stream.
func (m *Manager) pump(id string, lv *live) {
	defer m.wg.Done()
	m.mu.Lock()
	emit := m.emit
	m.mu.Unlock()
	for ev := range lv.sess.Subscribe() {
		m.observe(id, lv, ev)
		if emit != nil {
			emit(id, ev)
		}
	}
}

// observe maintains the live session's in-flight state from its OWN event stream. Only the top-level
// turn (Frame 0) opens/closes the turn; sub-agent frames belong to it. It does NOT interpret the
// stream into a render model: it buffers the running turn's raw events (any frame) so a reopening
// client replays them through the same client-side fold as the live stream. It also structures the
// tool calls into `forest` — for PERSISTENCE only. On TurnEnd(frame 0) it flushes the forest group to
// the store (best-effort: a persist error is swallowed — observability, not authority) and clears the
// in-flight state. State mutation is under m.mu; the disk write happens outside the lock.
func (m *Manager) observe(id string, lv *live, ev agentkit.Event) {
	m.mu.Lock()
	switch e := ev.(type) {
	case agentkit.TurnStart:
		if e.Frame == 0 {
			lv.running = true
			lv.events = nil
			lv.forest = newForest()
			if len(lv.pending) > 0 {
				lv.input, lv.pending = lv.pending[0], lv.pending[1:]
			}
		}
	case agentkit.ToolStart:
		if lv.forest != nil {
			lv.forest.start(e.ID, e.Frame, e.Tool, e.Args)
		}
	case agentkit.ToolEnd:
		if lv.forest != nil {
			lv.forest.end(e.ID, e.Result, errText(e.Err), e.Duration.Milliseconds(), e.Blocks)
		}
	case agentkit.TurnEnd:
		if e.Frame == 0 {
			var nodes []ToolNode
			if lv.forest != nil {
				nodes = lv.forest.snapshot()
			}
			lv.running = false
			lv.settling = true
			lv.idleSince = time.Now()
			lv.input = agentkit.Input{}
			lv.events = nil
			lv.forest = nil
			m.mu.Unlock()
			if err := m.store.AppendTools(id, nodes); err != nil { // outside the lock (disk I/O)
				m.log.Warn("tool forest persist failed", "chat", id, "err", err)
			}
			// The single server-side handle for an interactive turn's stop reason: agentkit returns it
			// (doesn't log) and the client gets it via the TurnEnd event, but the operator sees nothing
			// unless we log it here. Agent runs take a different path (the scheduler logs those).
			if e.Err != nil {
				m.log.Warn("turn ended with error", "chat", id, "err", e.Err)
			}
			if err := m.store.SetErr(id, errText(e.Err)); err != nil {
				m.log.Warn("turn outcome persist failed", "chat", id, "err", err)
			}
			m.mu.Lock()
			lv.settling = false
			m.mu.Unlock()
			return
		}
	}
	// Buffer the running turn's events for a mid-turn reopen — the SAME stream the live broadcast
	// delivers, so a reopen and a live turn render by one client-side fold. Skipped once TurnEnd(frame
	// 0) has cleared the turn (it returns above).
	if lv.running {
		lv.events = append(lv.events, ev)
	}
	m.mu.Unlock()
}

// Tools returns a chat's persisted per-turn tool forest, for rebuilding the nested forest on snapshot.
func (m *Manager) Tools(id string) ([][]ToolNode, error) { return m.store.LoadTools(id) }

// InflightTurn is the running turn handed to a client reopening mid-turn: the user's input, the
// images that came with it, the recording it was spoken as and the context it carries for the model
// with its label (recorded on submit, not yet persisted, not a stream event) plus the raw
// events streamed so far. The client replays the events through the SAME fold as the live stream, so
// a reopen and a live turn render by one path — no server-side render model to keep in sync. Running
// is false (zero value) when no turn is active; then the transcript alone is current.
type InflightTurn struct {
	Running      bool
	Input        string
	Images       []agentkit.Image
	Audio        *agentkit.Audio
	Context      string
	ContextLabel string
	Events       []agentkit.Event
}

// Running lists the chats whose turn is running now, sorted.
func (m *Manager) Running() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var ids []string
	for id, lv := range m.active {
		if lv.busy() { // until the outcome is written, so a run listed as finished has its Err
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// Inflight returns the running turn's state for id (zero value if the chat is not live or idle). The
// events slice is copied under the lock — the live turn keeps appending to lv.events after we return.
func (m *Manager) Inflight(id string) InflightTurn {
	m.mu.Lock()
	defer m.mu.Unlock()
	lv := m.active[id]
	if lv == nil || (!lv.running && !lv.submitted()) {
		return InflightTurn{}
	}
	events := make([]agentkit.Event, len(lv.events))
	copy(events, lv.events)
	in := lv.queued()
	return InflightTurn{
		Running:      true, // input recorded or turn started — a turn is in progress
		Input:        in.Text,
		Images:       in.Images,
		Audio:        in.Audio,
		Context:      in.Context,
		ContextLabel: in.ContextLabel,
		Events:       events,
	}
}

// errText renders an error as a wire string ("" for nil) — the store keeps a captured tool's error as
// text, mirroring the live ToolEnd wire form.
func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// forest accumulates one turn's tool calls from the live event stream, keyed by call id, in first-seen
// (start) order so parents precede children — the structure persisted as the turn's forest group at
// close. It is mutated only under Manager.mu (the pump writes it via observe).
type forest struct {
	order []uint64
	nodes map[uint64]*ToolNode
}

func newForest() *forest { return &forest{nodes: map[uint64]*ToolNode{}} }

// start records a call's opening (create-if-absent); parent is the enclosing call id (0 = top level).
func (f *forest) start(id, parent uint64, tool, args string) {
	if _, ok := f.nodes[id]; ok {
		return
	}
	f.nodes[id] = &ToolNode{ID: id, Parent: parent, Tool: tool, Args: args}
	f.order = append(f.order, id)
}

// end fills in a call's result, and the blocks it showed, once it returns. A missing start (should
// not happen) is ignored.
func (f *forest) end(id uint64, result, errText string, durationMs int64, blocks []agentkit.Block) {
	if n := f.nodes[id]; n != nil {
		n.Result, n.Err, n.DurationMs, n.Blocks = result, errText, durationMs, blocks
	}
}

// snapshot returns the turn's nodes in start order (parents before children).
func (f *forest) snapshot() []ToolNode {
	out := make([]ToolNode, 0, len(f.order))
	for _, id := range f.order {
		out = append(out, *f.nodes[id])
	}
	return out
}

// reap unloads idle sessions past idleTTL until CloseAll stops it.
func (m *Manager) reap() {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-m.stop:
			return
		case <-t.C:
			m.reapIdle()
		}
	}
}

func (m *Manager) reapIdle() {
	now := time.Now()
	var dead []*agentkit.Session
	var reaped []string
	m.mu.Lock()
	for id, lv := range m.active {
		if !lv.busy() && now.Sub(lv.idleSince) > idleTTL {
			dead = append(dead, lv.sess)
			reaped = append(reaped, id)
			delete(m.active, id) // remove FIRST so a concurrent Open spins a fresh one
		}
	}
	m.mu.Unlock()
	for i, s := range dead {
		s.Close() // closes the stream → its pump exits
		m.log.Debug("session reaped", "chat", reaped[i])
	}
}

// List returns every chat's metadata, most recent first.
func (m *Manager) List() ([]Meta, error) { return m.store.Metas() }

// Transcript returns a chat's persisted messages, for rendering a snapshot on open.
func (m *Manager) Transcript(id string) ([]agentkit.Message, error) { return m.store.Load(id) }

// MarkRead advances a chat's shared read cursor to its latest change (see Store.MarkRead).
func (m *Manager) MarkRead(id string) error { return m.store.MarkRead(id) }

// Rename gives a chat a name of the person's own (see Store.Rename).
func (m *Manager) Rename(id, name string) error { return m.store.Rename(id, name) }

// Delete stops a chat's live session (if any) and removes its transcript.
func (m *Manager) Delete(id string) error {
	m.mu.Lock()
	lv := m.active[id]
	delete(m.active, id)
	m.mu.Unlock()
	if lv != nil {
		lv.sess.Close()
	}
	m.log.Info("chat deleted", "chat", id)
	return m.store.Delete(id)
}

// CloseAll stops the reaper and closes every live session, then waits for their pumps to drain — the
// single global stop, called once on daemon shutdown. Idempotent.
func (m *Manager) CloseAll() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	close(m.stop)
	sessions := make([]*agentkit.Session, 0, len(m.active))
	for id, lv := range m.active {
		sessions = append(sessions, lv.sess)
		delete(m.active, id)
	}
	m.mu.Unlock()
	m.log.Info("closing all sessions", "count", len(sessions))
	for _, s := range sessions {
		s.Close()
	}
	m.wg.Wait()
}

// NewID mints a short random chat id. A crypto/rand failure would yield a colliding all-zero id, so
// it panics instead — the failure is catastrophic and near-impossible, not a case to paper over.
func NewID() string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		panic("chat: crypto/rand failed: " + err.Error())
	}
	return hex.EncodeToString(b)
}
